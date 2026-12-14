package authz

import (
	cfg "IpacPanel/controller/src/config"
	"IpacPanel/controller/src/msg"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"sync"
	"time"
)

// 登录 PoW 使用陷门 VDF: 客户端对挑战做 steps 次顺序平方, 服务端借助 RSA 陷门在常数内存内快速验证.
// 挑战由 HMAC 签名, 服务端不保存任何客户端数据.
const (
	loginPowVersion         = 3
	loginPowMessagePrefix   = "ipac-pow-v3"
	loginPowSaltBytes       = 16
	loginPowModulusBytes    = 256
	loginPowHashBytes       = 256
	loginPowKeyBytes        = 32
	loginPowKeyBits         = 2048
	loginPowSaltHexLength   = loginPowSaltBytes * 2
	loginPowModulusHexLen   = loginPowModulusBytes * 2
	loginPowHashHexLength   = loginPowHashBytes * 2
	loginPowSignatureLength = sha256.Size * 2
)

var two = big.NewInt(2)

// LoginPowChallenge 是 GET /api/auth/pow 返回的挑战.
type LoginPowChallenge struct {
	Enabled   bool   `json:"enabled"`
	Version   int    `json:"v"`
	Salt      string `json:"salt"`
	Timestamp int64  `json:"timestamp"`
	Steps     int    `json:"steps"`
	Modulus   string `json:"modulus"`
	Signature string `json:"signature"`
}

// LoginPowProof 是登录请求中由客户端计算出的证明.
type LoginPowProof struct {
	Salt      string `json:"salt"`
	Timestamp int64  `json:"timestamp"`
	Steps     int    `json:"steps"`
	Modulus   string `json:"modulus"`
	Signature string `json:"signature"`
	Hash      string `json:"hash"`
}

// loginPowServerKey 持有 RSA 模数, 陷门和挑战签名密钥, 均只存在于进程内存.
type loginPowServerKey struct {
	n            *big.Int
	p            *big.Int
	q            *big.Int
	pMinus1      *big.Int
	qMinus1      *big.Int
	qInv         *big.Int
	modulusBytes []byte
	hmacKey      []byte
}

var (
	loginPowServerKeyOnce  sync.Once
	loginPowServerKeyValue *loginPowServerKey
)

func getLoginPowServerKey() *loginPowServerKey {
	loginPowServerKeyOnce.Do(func() {
		privateKey, err := rsa.GenerateKey(rand.Reader, loginPowKeyBits)
		if err != nil {
			panic(fmt.Sprintf("生成登录 PoW 密钥失败: %v", err))
		}
		p, q := privateKey.Primes[0], privateKey.Primes[1]
		one := big.NewInt(1)
		modulusBytes := make([]byte, loginPowModulusBytes)
		privateKey.N.FillBytes(modulusBytes)
		hmacKey := make([]byte, loginPowKeyBytes)
		if _, err := rand.Read(hmacKey); err != nil {
			panic(fmt.Sprintf("生成登录 PoW 签名密钥失败: %v", err))
		}
		loginPowServerKeyValue = &loginPowServerKey{
			n:            privateKey.N,
			p:            p,
			q:            q,
			pMinus1:      new(big.Int).Sub(p, one),
			qMinus1:      new(big.Int).Sub(q, one),
			qInv:         new(big.Int).ModInverse(q, p),
			modulusBytes: modulusBytes,
			hmacKey:      hmacKey,
		}
	})
	return loginPowServerKeyValue
}

// GetLoginPowChallenge 按当前配置生成挑战, POW 关闭时返回 nil.
func GetLoginPowChallenge() *LoginPowChallenge {
	if !cfg.IsPowEnabled() {
		return nil
	}
	return newLoginPowChallenge(cfg.GetPowConfig(), time.Now().UnixMilli(), getLoginPowServerKey())
}

func newLoginPowChallenge(pow cfg.PowConfig, now int64, key *loginPowServerKey) *LoginPowChallenge {
	challenge := &LoginPowChallenge{
		Enabled:   true,
		Version:   loginPowVersion,
		Salt:      randomSaltHex(),
		Timestamp: now,
		Steps:     pow.Steps,
		Modulus:   hex.EncodeToString(key.modulusBytes),
	}
	challenge.Signature = hex.EncodeToString(loginPowSignature(challenge, key.hmacKey))
	return challenge
}

func randomSaltHex() string {
	salt := make([]byte, loginPowSaltBytes)
	if _, err := rand.Read(salt); err != nil {
		panic(fmt.Sprintf("生成登录 PoW salt 失败: %v", err))
	}
	return hex.EncodeToString(salt)
}

// loginPowCanonical 是仅服务端使用的签名原文.
func loginPowCanonical(challenge *LoginPowChallenge) []byte {
	return []byte(fmt.Sprintf("ipac-pow-v%d\n%d\n%s\n%d\n%d\n%s",
		loginPowVersion,
		challenge.Version,
		challenge.Salt,
		challenge.Timestamp,
		challenge.Steps,
		challenge.Modulus,
	))
}

func loginPowSignature(challenge *LoginPowChallenge, key []byte) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write(loginPowCanonical(challenge))
	return mac.Sum(nil)
}

// ValidateLoginPow 校验登录请求携带的证明, POW 关闭时直接通过.
func ValidateLoginPow(ctx context.Context, username string, password string, proof *LoginPowProof) error {
	if !cfg.IsPowEnabled() {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if proof == nil {
		return errors.New(msg.PoWParamsInvalid)
	}
	return validateLoginPowWithKey(ctx, cfg.GetPowConfig(), getLoginPowServerKey(), proof, username, password, time.Now().UnixMilli())
}

func validateLoginPowWithKey(ctx context.Context, pow cfg.PowConfig, key *loginPowServerKey, proof *LoginPowProof, username string, password string, now int64) error {
	if proof == nil {
		return errors.New(msg.PoWParamsInvalid)
	}
	saltHex := strings.ToLower(proof.Salt)
	modulusHex := strings.ToLower(proof.Modulus)
	hashHex := strings.ToLower(proof.Hash)
	signatureHex := strings.ToLower(proof.Signature)
	if len(saltHex) != loginPowSaltHexLength ||
		len(modulusHex) != loginPowModulusHexLen ||
		len(hashHex) != loginPowHashHexLength ||
		len(signatureHex) != loginPowSignatureLength {
		return errors.New(msg.PoWParamsInvalid)
	}
	saltBytes, err := hex.DecodeString(saltHex)
	if err != nil || len(saltBytes) != loginPowSaltBytes {
		return errors.New(msg.PoWParamsInvalid)
	}
	if _, err := hex.DecodeString(modulusHex); err != nil {
		return errors.New(msg.PoWParamsInvalid)
	}
	hashBytes, err := hex.DecodeString(hashHex)
	if err != nil || len(hashBytes) != loginPowHashBytes {
		return errors.New(msg.PoWParamsInvalid)
	}
	signatureBytes, err := hex.DecodeString(signatureHex)
	if err != nil || len(signatureBytes) != sha256.Size {
		return errors.New(msg.PoWParamsInvalid)
	}
	if proof.Timestamp <= 0 || proof.Steps <= 0 {
		return errors.New(msg.PoWParamsInvalid)
	}

	challenge := &LoginPowChallenge{
		Version:   loginPowVersion,
		Salt:      saltHex,
		Timestamp: proof.Timestamp,
		Steps:     proof.Steps,
		Modulus:   modulusHex,
	}
	if !hmac.Equal(signatureBytes, loginPowSignature(challenge, key.hmacKey)) {
		return errors.New(msg.PoWVerificationFailed)
	}
	if pow.TimestampMaxSkew <= 0 || pow.Steps <= 0 {
		return errors.New(msg.PoWParamsInvalid)
	}
	age := now - proof.Timestamp
	if age < 0 || age > int64(pow.TimestampMaxSkew)*1000 {
		return errors.New(msg.PoWTimestampExpired)
	}
	if proof.Steps != pow.Steps {
		return errors.New(msg.PoWParamsInvalid)
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	message := buildLoginPowMessage(proof.Timestamp, saltBytes, NormalizeUsername(username), []byte(password))
	x := loginPowX(message, key.n)
	expected := key.powMod(x, proof.Steps)
	expectedBytes := make([]byte, loginPowHashBytes)
	expected.FillBytes(expectedBytes)
	if subtle.ConstantTimeCompare(expectedBytes, hashBytes) != 1 {
		return errors.New(msg.PoWVerificationFailed)
	}
	return nil
}

// powMod 用 CRT 计算 x^(2^steps) mod n, 服务端验证成本约为客户端的一次陷门求幂.
func (k *loginPowServerKey) powMod(x *big.Int, steps int) *big.Int {
	m1 := new(big.Int).Exp(x, new(big.Int).Exp(two, big.NewInt(int64(steps)), k.pMinus1), k.p)
	m2 := new(big.Int).Exp(x, new(big.Int).Exp(two, big.NewInt(int64(steps)), k.qMinus1), k.q)
	h := new(big.Int).Sub(m1, m2)
	h.Mul(h, k.qInv)
	h.Mod(h, k.p)
	h.Mul(h, k.q)
	return h.Add(h, m2)
}

// loginPowX 与前端一致: SHA-256(message) mod N, 并避免 0/1 固定点.
func loginPowX(message []byte, n *big.Int) *big.Int {
	digest := sha256.Sum256(message)
	x := new(big.Int).SetBytes(digest[:])
	x.Mod(x, n)
	if x.Cmp(two) < 0 {
		x.Add(x, two)
	}
	return x
}

// buildLoginPowMessage 与前端逐字节一致: 前缀 + u64be(timestamp) + 长度前缀字段.
func buildLoginPowMessage(timestamp int64, salt []byte, username string, password []byte) []byte {
	userBytes := []byte(username)
	capacity := len(loginPowMessagePrefix) + 8 + 4 + len(salt) + 4 + len(userBytes) + 4 + len(password)
	buf := make([]byte, 0, capacity)
	buf = append(buf, loginPowMessagePrefix...)
	ts := u64be(uint64(timestamp))
	buf = append(buf, ts[:]...)
	buf = appendLengthPrefixed(buf, salt)
	buf = appendLengthPrefixed(buf, userBytes)
	buf = appendLengthPrefixed(buf, password)
	return buf
}

func appendLengthPrefixed(buf []byte, value []byte) []byte {
	n := u32be(uint32(len(value)))
	buf = append(buf, n[:]...)
	return append(buf, value...)
}

func u64be(value uint64) [8]byte {
	var out [8]byte
	binary.BigEndian.PutUint64(out[:], value)
	return out
}

func u32be(value uint32) [4]byte {
	var out [4]byte
	binary.BigEndian.PutUint32(out[:], value)
	return out
}
