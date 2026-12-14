package authz

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math/big"
	"strings"
	"testing"
	"time"

	cfg "IpacPanel/controller/src/config"
	"IpacPanel/controller/src/msg"
)

var testPowServerKey = mustTestPowServerKey()

func mustTestPowServerKey() *loginPowServerKey {
	privateKey, err := rsa.GenerateKey(rand.Reader, 1024)
	if err != nil {
		panic(err)
	}
	p, q := privateKey.Primes[0], privateKey.Primes[1]
	one := big.NewInt(1)
	modulusBytes := make([]byte, loginPowModulusBytes)
	privateKey.N.FillBytes(modulusBytes)
	hmacKey := make([]byte, loginPowKeyBytes)
	for i := range hmacKey {
		hmacKey[i] = byte(i)
	}
	return &loginPowServerKey{
		n:            privateKey.N,
		p:            p,
		q:            q,
		pMinus1:      new(big.Int).Sub(p, one),
		qMinus1:      new(big.Int).Sub(q, one),
		qInv:         new(big.Int).ModInverse(q, p),
		modulusBytes: modulusBytes,
		hmacKey:      hmacKey,
	}
}

func testPowConfig() cfg.PowConfig {
	return cfg.PowConfig{
		Enabled:          true,
		Steps:            4096,
		TimestampMaxSkew: 60,
	}
}

func testPowSalt() []byte {
	salt := make([]byte, loginPowSaltBytes)
	for i := range salt {
		salt[i] = byte(i)
	}
	return salt
}

func buildTestProof(t *testing.T, pow cfg.PowConfig, key *loginPowServerKey, username string, password string, timestamp int64) *LoginPowProof {
	t.Helper()
	salt := testPowSalt()
	saltHex := hex.EncodeToString(salt)
	challenge := &LoginPowChallenge{
		Enabled:   true,
		Version:   loginPowVersion,
		Salt:      saltHex,
		Timestamp: timestamp,
		Steps:     pow.Steps,
		Modulus:   hex.EncodeToString(key.modulusBytes),
	}
	signature := loginPowSignature(challenge, key.hmacKey)
	message := buildLoginPowMessage(timestamp, salt, NormalizeUsername(username), []byte(password))
	value := loginPowX(message, key.n)
	for range pow.Steps {
		value.Mul(value, value)
		value.Mod(value, key.n)
	}
	hash := make([]byte, loginPowHashBytes)
	value.FillBytes(hash)
	return &LoginPowProof{
		Salt:      saltHex,
		Timestamp: timestamp,
		Steps:     pow.Steps,
		Modulus:   hex.EncodeToString(key.modulusBytes),
		Signature: hex.EncodeToString(signature),
		Hash:      hex.EncodeToString(hash),
	}
}

func TestBuildLoginPowMessageEncoding(t *testing.T) {
	message := buildLoginPowMessage(1730000000000, testPowSalt(), "admin", []byte("p@ss"))
	const want = "697061632d706f772d763300000192cc09140000000010000102030405060708090a0b0c0d0e0f0000000561646d696e0000000470407373"
	if got := hex.EncodeToString(message); got != want {
		t.Fatalf("msg 编码不一致\n got: %s\nwant: %s", got, want)
	}
}

func TestLoginPowCanonicalSignature(t *testing.T) {
	key := testPowServerKey
	challenge := &LoginPowChallenge{
		Enabled:   true,
		Version:   loginPowVersion,
		Salt:      "00112233445566778899aabbccddeeff",
		Timestamp: 1730000000000,
		Steps:     1250000,
		Modulus:   strings.Repeat("ab", loginPowModulusBytes),
	}
	canonical := "ipac-pow-v3\n3\n00112233445566778899aabbccddeeff\n1730000000000\n1250000\n" + strings.Repeat("ab", loginPowModulusBytes)
	if got := string(loginPowCanonical(challenge)); got != canonical {
		t.Fatalf("canonical 不一致\n got: %q\nwant: %q", got, canonical)
	}
	mac := hmac.New(sha256.New, key.hmacKey)
	mac.Write([]byte(canonical))
	if got := hex.EncodeToString(loginPowSignature(challenge, key.hmacKey)); got != hex.EncodeToString(mac.Sum(nil)) {
		t.Fatalf("HMAC 不一致: %s", got)
	}
}

func TestNewLoginPowChallenge(t *testing.T) {
	pow := testPowConfig()
	key := testPowServerKey
	first := newLoginPowChallenge(pow, 1730000000000, key)
	second := newLoginPowChallenge(pow, 1730000000000, key)
	if first == nil || second == nil {
		t.Fatal("挑战生成失败")
	}
	if len(first.Salt) != loginPowSaltHexLength {
		t.Fatalf("salt 长度 = %d, want %d", len(first.Salt), loginPowSaltHexLength)
	}
	if len(first.Modulus) != loginPowModulusHexLen || len(first.Signature) != loginPowSignatureLength {
		t.Fatalf("挑战字段长度错误: %+v", first)
	}
	if first.Version != loginPowVersion || first.Steps != pow.Steps {
		t.Fatalf("挑战参数错误: %+v", first)
	}
	if first.Salt == second.Salt {
		t.Fatal("salt 应每次随机")
	}
	if !hmac.Equal(mustHex(t, first.Signature), loginPowSignature(first, key.hmacKey)) {
		t.Fatal("挑战签名无效")
	}
	tampered := *first
	tampered.Timestamp++
	if hmac.Equal(mustHex(t, first.Signature), loginPowSignature(&tampered, key.hmacKey)) {
		t.Fatal("时间戳变更后签名应失效")
	}
}

func mustHex(t *testing.T, value string) []byte {
	t.Helper()
	decoded, err := hex.DecodeString(value)
	if err != nil {
		t.Fatalf("解码失败: %v", err)
	}
	return decoded
}

func TestValidateLoginPowWithKeyValid(t *testing.T) {
	pow := testPowConfig()
	key := testPowServerKey
	now := int64(1730000000000)
	proof := buildTestProof(t, pow, key, "admin", "p@ss", now)
	if err := validateLoginPowWithKey(context.Background(), pow, key, proof, " admin ", "p@ss", now+1000); err != nil {
		t.Fatalf("合法证明校验失败: %v", err)
	}
}

func TestValidateLoginPowWithKeyRejects(t *testing.T) {
	pow := testPowConfig()
	key := testPowServerKey
	now := int64(1730000000000)
	valid := func() *LoginPowProof { return buildTestProof(t, pow, key, "admin", "p@ss", now) }

	cases := []struct {
		name      string
		proof     func() *LoginPowProof
		at        int64
		username  string
		password  string
		wantError string
	}{
		{name: "nil proof", proof: func() *LoginPowProof { return nil }, at: now, username: "admin", password: "p@ss", wantError: msg.PoWParamsInvalid},
		{name: "过期", proof: valid, at: now + int64(pow.TimestampMaxSkew)*1000 + 1, username: "admin", password: "p@ss", wantError: msg.PoWTimestampExpired},
		{name: "时间戳在未来", proof: valid, at: now - 1000, username: "admin", password: "p@ss", wantError: msg.PoWTimestampExpired},
		{name: "错误密码", proof: valid, at: now, username: "admin", password: "wrong", wantError: msg.PoWVerificationFailed},
		{name: "篡改签名", proof: func() *LoginPowProof {
			proof := valid()
			proof.Signature = strings.Repeat("0", loginPowSignatureLength)
			return proof
		}, at: now, username: "admin", password: "p@ss", wantError: msg.PoWVerificationFailed},
		{name: "篡改 hash", proof: func() *LoginPowProof {
			proof := valid()
			proof.Hash = strings.Repeat("ab", loginPowHashBytes)
			return proof
		}, at: now, username: "admin", password: "p@ss", wantError: msg.PoWVerificationFailed},
		{name: "步数不符", proof: func() *LoginPowProof {
			proof := valid()
			proof.Steps = pow.Steps + 1
			return proof
		}, at: now, username: "admin", password: "p@ss", wantError: msg.PoWVerificationFailed},
		{name: "模数不符", proof: func() *LoginPowProof {
			proof := valid()
			proof.Modulus = strings.Repeat("ab", loginPowModulusBytes)
			return proof
		}, at: now, username: "admin", password: "p@ss", wantError: msg.PoWVerificationFailed},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := validateLoginPowWithKey(context.Background(), pow, key, tc.proof(), tc.username, tc.password, tc.at); err == nil || err.Error() != tc.wantError {
				t.Fatalf("错误 = %v, want %s", err, tc.wantError)
			}
		})
	}
}

func TestValidateLoginPowWithKeyFormat(t *testing.T) {
	pow := testPowConfig()
	key := testPowServerKey
	now := int64(1730000000000)
	cases := []struct {
		name   string
		mutate func(p *LoginPowProof)
	}{
		{name: "salt 非 hex", mutate: func(p *LoginPowProof) { p.Salt = "zz" }},
		{name: "salt 长度错误", mutate: func(p *LoginPowProof) { p.Salt = "0011" }},
		{name: "modulus 非 hex", mutate: func(p *LoginPowProof) { p.Modulus = "zz" }},
		{name: "modulus 长度错误", mutate: func(p *LoginPowProof) { p.Modulus = "0011" }},
		{name: "hash 非 hex", mutate: func(p *LoginPowProof) { p.Hash = "zz" }},
		{name: "hash 长度错误", mutate: func(p *LoginPowProof) { p.Hash = "0011" }},
		{name: "signature 非 hex", mutate: func(p *LoginPowProof) { p.Signature = "zz" }},
		{name: "signature 长度错误", mutate: func(p *LoginPowProof) { p.Signature = "0011" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			proof := buildTestProof(t, pow, key, "admin", "p@ss", now)
			tc.mutate(proof)
			err := validateLoginPowWithKey(context.Background(), pow, key, proof, "admin", "p@ss", now)
			if err == nil || err.Error() != msg.PoWParamsInvalid {
				t.Fatalf("错误 = %v, want %s", err, msg.PoWParamsInvalid)
			}
		})
	}
}

func TestValidateLoginPowWithKeyUppercaseHex(t *testing.T) {
	pow := testPowConfig()
	key := testPowServerKey
	now := int64(1730000000000)
	proof := buildTestProof(t, pow, key, "admin", "p@ss", now)
	proof.Salt = strings.ToUpper(proof.Salt)
	proof.Modulus = strings.ToUpper(proof.Modulus)
	proof.Hash = strings.ToUpper(proof.Hash)
	proof.Signature = strings.ToUpper(proof.Signature)
	if err := validateLoginPowWithKey(context.Background(), pow, key, proof, "admin", "p@ss", now); err != nil {
		t.Fatalf("大写十六进制应通过: %v", err)
	}
}

func TestValidateLoginPowWithKeyContextCanceled(t *testing.T) {
	pow := testPowConfig()
	key := testPowServerKey
	now := int64(1730000000000)
	proof := buildTestProof(t, pow, key, "admin", "p@ss", now)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := validateLoginPowWithKey(ctx, pow, key, proof, "admin", "p@ss", now); err == nil {
		t.Fatal("已取消的上下文应返回错误")
	}
}

func TestLoginPowVector(t *testing.T) {
	const (
		modulusHex = "a73e2e096c6fbf50673dc88dd01b9c7cbf9023df509402fa728972560e7529e9ba4890871430f8916f7f2f761acf9581e4a3c294e1d2789afc60fd7b43ad632527a97b803215cd870981c28fa8b3cf2d1ba96cca30537d6df8ef5a8826e5c6e83606f00de5dc1801b89cff657207034c31e76425f81c98ad27b42fcb1b921e21ac12e2175b27753464df6ba70a9e73b6f815bbbcaf8ee1d81b60b0de1f6760ef1d07ee55e2430df133dfcab76a41b4cf85e8bf092e0e94259bdcc1abac2dd3b7bbefb5edf708858a32dc1a3900ff551148c0ebc0c7ec7622fc4395efb2f1a93010919153f4229fe471240115b5ee2dbc2ca4fc73da5b74ed4e68ee4e32905daf"
		expected   = "17ec7a1fffe59ccf39a670e8e3fc8ef8b58116b05a47ba61059ee0a05ff32b2fefc6279b9313126dac5a413d3eb1611f6eb7dbb33c7aa3985a7dc7cf8286d600ea197588eae81e5e8d778af238d3d4d5cad55f8380c3c0092d97fd82c0478b08bb903a631b06389109f73e151667315824885f8b89d2404d30624f64ee482de60909f569a8f334a3a938fd3fbb1b32b29ea316d556b2a5d9d44461f637444c82ffeb8b271b04220e2d830c7594766f90d2322e52cb8013870d0477740945fa91f996cfcbee842f89fe6e552c51fa7e969c411e09d918a5dea4fc7b786be8aa55a450db9a493b55a21319ba286d0ddfeee752ea783f99f31c8f7151d8934240ca"
	)
	salt, err := hex.DecodeString("00112233445566778899aabbccddeeff")
	if err != nil {
		t.Fatal(err)
	}
	modulus, ok := new(big.Int).SetString(modulusHex, 16)
	if !ok {
		t.Fatal("modulus 解析失败")
	}
	message := buildLoginPowMessage(1730000000000, salt, "alice", []byte("secret"))
	value := loginPowX(message, modulus)
	for range 10000 {
		value.Mul(value, value)
		value.Mod(value, modulus)
	}
	if got := fmt.Sprintf("%0512x", value); got != expected {
		t.Fatalf("向量不一致\n got: %s\nwant: %s", got, expected)
	}
}

func BenchmarkValidateLoginPowVerify(b *testing.B) {
	key := getLoginPowServerKey()
	pow := cfg.PowConfig{Enabled: true, Steps: 1250000, TimestampMaxSkew: 60}
	now := time.Now().UnixMilli()
	challenge := newLoginPowChallenge(pow, now, key)
	salt, err := hex.DecodeString(challenge.Salt)
	if err != nil {
		b.Fatal(err)
	}
	message := buildLoginPowMessage(challenge.Timestamp, salt, "admin", []byte("p@ss"))
	value := loginPowX(message, key.n)
	for range pow.Steps {
		value.Mul(value, value)
		value.Mod(value, key.n)
	}
	hash := make([]byte, loginPowHashBytes)
	value.FillBytes(hash)
	proof := &LoginPowProof{
		Salt:      challenge.Salt,
		Timestamp: challenge.Timestamp,
		Steps:     challenge.Steps,
		Modulus:   challenge.Modulus,
		Signature: challenge.Signature,
		Hash:      hex.EncodeToString(hash),
	}
	b.ResetTimer()
	for range b.N {
		if err := validateLoginPowWithKey(context.Background(), pow, key, proof, "admin", "p@ss", now); err != nil {
			b.Fatal(err)
		}
	}
}

func TestLoginPowCRTMatchesDirect(t *testing.T) {
	key := testPowServerKey
	for _, steps := range []int{1, 2, 4096, 1250000} {
		digest := sha256.Sum256([]byte(fmt.Sprintf("x-%d", steps)))
		x := new(big.Int).SetBytes(digest[:])
		x.Mod(x, key.n)
		if x.Cmp(two) < 0 {
			x.Add(x, two)
		}
		direct := new(big.Int).Set(x)
		for range steps {
			direct.Mul(direct, direct)
			direct.Mod(direct, key.n)
		}
		if got := key.powMod(x, steps); got.Cmp(direct) != 0 {
			t.Fatalf("steps=%d CRT 结果不一致", steps)
		}
	}
}
