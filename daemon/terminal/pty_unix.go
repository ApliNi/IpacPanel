//go:build !windows

package terminal

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"sync"
	"syscall"

	"github.com/creack/pty"
)

type Proxy struct {
	readCloser   io.ReadCloser
	writeCloser  io.WriteCloser
	cmd          *exec.Cmd
	processTree  *ProcessTree
	ptyFile      *os.File
	inputWriter  *encodingAwareWriter
	outputReader *encodingAwareReader
	closeMu      sync.Mutex
	closeCalled  bool
	killMu       sync.Mutex
	killCalled   bool
}

func Start(path string, argv []string, usePTY bool, inputEncoding string, outputEncoding string, cols uint16, rows uint16) (*Proxy, error) {
	cmd, err := buildUnixCommand(path, argv)
	if err != nil {
		return nil, err
	}
	if usePTY {
		cmd.Env = defaultTerminalEnv(cmd.Env, false)
	}
	if _, ok := NormalizeTerminalEncoding(inputEncoding); !ok {
		return nil, errors.New("terminal encoding is invalid")
	}
	if _, ok := NormalizeTerminalEncoding(outputEncoding); !ok {
		return nil, errors.New("terminal encoding is invalid")
	}
	inputEncoding, _ = NormalizeTerminalEncoding(inputEncoding)
	outputEncoding, _ = NormalizeTerminalEncoding(outputEncoding)
	var proxy *Proxy
	if usePTY {
		cols, rows = normalizePTYSize(cols, rows)
		proxy, err = startUnixPTY(cmd, cols, rows)
	} else {
		proxy, err = startUnixPipe(cmd)
	}
	if err != nil {
		return nil, err
	}
	proxy.outputReader = newEncodingAwareReader(proxy.readCloser, outputEncoding)
	proxy.inputWriter = newEncodingAwareWriter(proxy.writeCloser, inputEncoding)
	return proxy, nil
}

func buildUnixCommand(path string, argv []string) (*exec.Cmd, error) {
	var cmd *exec.Cmd
	if len(argv) == 0 {
		return nil, errors.New("command is empty")
	}
	if argv[0] == "" {
		return nil, errors.New("command is empty")
	}
	cmd = exec.Command(argv[0], argv[1:]...)
	if path != "" {
		cmd.Dir = path
	}
	return cmd, nil
}

func BuildCommand(path string, argv []string) (*exec.Cmd, error) {
	return buildUnixCommand(path, argv)
}

func startUnixPTY(cmd *exec.Cmd, cols uint16, rows uint16) (*Proxy, error) {
	processTree, err := NewProcessTree()
	if err != nil {
		return nil, err
	}
	processTree.PrepareCommand(cmd, true)
	f, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: cols, Rows: rows})
	if err != nil {
		_ = processTree.Close()
		return nil, err
	}
	tree, err := attachProcessTree(processTree, cmd, func() { _ = f.Close() })
	if err != nil {
		return nil, err
	}
	return &Proxy{
		readCloser:  f,
		writeCloser: f,
		cmd:         cmd,
		processTree: tree,
		ptyFile:     f,
	}, nil
}

// attachProcessTree 在进程启动后关联进程树, 返回实际可用的进程树.
// 进程已退出时返回 nil (忽略进程树); 关联失败时关闭句柄与进程并返回关联错误或与终止错误的合并.
func attachProcessTree(processTree *ProcessTree, cmd *exec.Cmd, closeHandles func()) (*ProcessTree, error) {
	if err := processTree.AttachCommand(cmd); err != nil {
		if errors.Is(err, ErrProcessAlreadyExited) {
			_ = processTree.Close()
			return nil, nil
		}
		closeHandles()
		if killErr := cmd.Process.Kill(); killErr != nil && !errors.Is(killErr, os.ErrProcessDone) && !errors.Is(killErr, syscall.ESRCH) {
			_ = processTree.Close()
			return nil, errors.Join(err, killErr)
		}
		_ = cmd.Wait()
		_ = processTree.Close()
		return nil, err
	}
	return processTree, nil
}

func startUnixPipe(cmd *exec.Cmd) (*Proxy, error) {
	processTree, err := NewProcessTree()
	if err != nil {
		return nil, err
	}
	processTree.PrepareCommand(cmd, false)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		_ = processTree.Close()
		return nil, err
	}
	pr, pw, err := os.Pipe()
	if err != nil {
		_ = stdin.Close()
		_ = processTree.Close()
		return nil, err
	}
	cmd.Stdout = pw
	cmd.Stderr = pw
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		_ = pr.Close()
		_ = pw.Close()
		_ = processTree.Close()
		return nil, err
	}
	_ = pw.Close()
	tree, err := attachProcessTree(processTree, cmd, func() {
		_ = stdin.Close()
		_ = pr.Close()
	})
	if err != nil {
		return nil, err
	}
	return &Proxy{
		readCloser:  pr,
		writeCloser: stdin,
		cmd:         cmd,
		processTree: tree,
	}, nil
}

func (p *Proxy) Read(b []byte) (int, error) {
	if p.outputReader != nil {
		return p.outputReader.Read(b)
	}
	return p.readCloser.Read(b)
}

func (p *Proxy) Write(b []byte) (int, error) {
	if p.inputWriter != nil {
		return p.inputWriter.Write(b)
	}
	return p.writeCloser.Write(b)
}

func (p *Proxy) Resize(cols, rows uint16) error {
	if p.ptyFile == nil {
		return nil
	}
	if onceCalled(&p.closeMu, &p.closeCalled) {
		return nil
	}
	cols, rows = normalizePTYSize(cols, rows)
	return pty.Setsize(p.ptyFile, &pty.Winsize{Cols: cols, Rows: rows})
}

func (p *Proxy) PID() int {
	if p == nil || p.cmd == nil || p.cmd.Process == nil {
		return 0
	}
	return p.cmd.Process.Pid
}

func (p *Proxy) Close() error {
	if p == nil {
		return nil
	}
	if !beginOnce(&p.closeMu, &p.closeCalled) {
		return nil
	}

	var errs []error
	if p.processTree != nil {
		errs = append(errs, p.processTree.Interrupt())
	} else if p.cmd != nil && p.cmd.Process != nil {
		errs = append(errs, p.cmd.Process.Signal(os.Interrupt))
	}
	if p.ptyFile != nil {
		errs = append(errs, p.ptyFile.Close())
		return errors.Join(errs...)
	}
	if p.writeCloser != nil {
		errs = append(errs, p.writeCloser.Close())
	}
	if p.readCloser != nil {
		errs = append(errs, p.readCloser.Close())
	}
	return errors.Join(errs...)
}

func (p *Proxy) Kill() error {
	if p == nil {
		return nil
	}
	if !beginOnce(&p.killMu, &p.killCalled) {
		return nil
	}

	if p.processTree != nil {
		return p.processTree.Kill()
	}
	if p.cmd != nil && p.cmd.Process != nil {
		return p.cmd.Process.Kill()
	}
	return p.Close()
}

func (p *Proxy) Wait() error {
	if p.cmd == nil {
		return nil
	}
	err := p.cmd.Wait()
	p.CleanupProcessTree()
	return err
}

func (p *Proxy) NotifyReadClosed() {}
