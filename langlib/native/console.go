package native

import (
	"bufio"
	"io"
	"os"
	"sync"
)

// ConsoleFile is a standard or redirected console stream.
// It mirrors langlib/std/console.xmcpp and Go's os.File for stdin/stdout/stderr.
type ConsoleFile struct {
	fd     int
	name   string
	file   *os.File
	reader *bufio.Reader
	writer io.Writer
	closed bool
	mu     sync.Mutex
}

func NewConsoleFile(fd int, name string, file *os.File) *ConsoleFile {
	cf := &ConsoleFile{fd: fd, name: name, file: file, writer: file}
	if file != nil && fd == StdinFd {
		cf.reader = bufio.NewReader(file)
	}
	return cf
}

func NewConsoleFileRW(name string, r io.Reader, w io.Writer) *ConsoleFile {
	cf := &ConsoleFile{fd: -1, name: name, writer: w}
	if r != nil {
		cf.reader = bufio.NewReader(r)
	}
	return cf
}

func (f *ConsoleFile) Filename() string { return f.name }
func (f *ConsoleFile) Fileno() int      { return f.fd }

func (f *ConsoleFile) ensureOpen(op string) error {
	if f.closed {
		return NewIoError(9, op+" "+f.name+": file closed")
	}
	return nil
}

func (f *ConsoleFile) Write(data string) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.ensureOpen("write"); err != nil {
		return 0, err
	}
	if f.writer == nil {
		return 0, NewIoError(9, "write "+f.name+": stream is not writable")
	}
	n, err := writeAll(f.writer, data)
	if err != nil {
		return n, wrapIO("write", f.name, err)
	}
	return n, nil
}

func (f *ConsoleFile) WriteLine(data string) error {
	if _, err := f.Write(data + "\n"); err != nil {
		return err
	}
	return f.Flush()
}

func (f *ConsoleFile) TryReadLine() (string, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.ensureOpen("read"); err != nil {
		return "", false, err
	}
	if f.reader == nil {
		if f.file == nil {
			return "", false, NewIoError(9, "read "+f.name+": stream is not readable")
		}
		f.reader = bufio.NewReader(f.file)
	}
	line, ok, err := readLine(f.reader)
	if err != nil {
		return "", false, wrapIO("read", f.name, err)
	}
	return line, ok, nil
}

func (f *ConsoleFile) ReadLine() (string, error) {
	line, ok, err := f.TryReadLine()
	if err != nil {
		return "", err
	}
	if !ok {
		return "", nil
	}
	return line, nil
}

func (f *ConsoleFile) IsTTY() bool {
	return isTTYFile(f.file)
}

func (f *ConsoleFile) Flush() error {
	return f.ensureOpen("flush")
}

func (f *ConsoleFile) Close() {
	if f.fd == StdinFd || f.fd == StdoutFd || f.fd == StderrFd {
		return
	}
	f.closed = true
}

var (
	defaultIn  = NewConsoleFile(StdinFd, "/dev/stdin", os.Stdin)
	defaultOut = NewConsoleFile(StdoutFd, "/dev/stdout", os.Stdout)
	defaultErr = NewConsoleFile(StderrFd, "/dev/stderr", os.Stderr)
)

func StdIn() *ConsoleFile  { return defaultIn }
func StdOut() *ConsoleFile { return defaultOut }
func StdErr() *ConsoleFile { return defaultErr }

// Console is the process console facade.
type Console struct {
	in  *ConsoleFile
	out *ConsoleFile
	err *ConsoleFile
}

func DefaultConsole() *Console {
	return &Console{in: StdIn(), out: StdOut(), err: StdErr()}
}

func NewConsole(in, out, err *ConsoleFile) *Console {
	return &Console{in: in, out: out, err: err}
}

func (c *Console) Print(args ...any) error {
	_, err := c.out.Write(JoinValues(args...))
	return err
}

func (c *Console) Println(args ...any) error {
	if _, err := c.out.Write(JoinValues(args...) + "\n"); err != nil {
		return err
	}
	return c.out.Flush()
}

func (c *Console) Eprint(args ...any) error {
	_, err := c.err.Write(JoinValues(args...))
	return err
}

func (c *Console) Eprintln(args ...any) error {
	if _, err := c.err.Write(JoinValues(args...) + "\n"); err != nil {
		return err
	}
	return c.err.Flush()
}

func (c *Console) ReadLine() (string, error) {
	return c.in.ReadLine()
}

func (c *Console) TryReadLine() (string, bool, error) {
	return c.in.TryReadLine()
}

func (c *Console) Prompt(message string) (string, error) {
	if err := c.Print(message); err != nil {
		return "", err
	}
	if err := c.out.Flush(); err != nil {
		return "", err
	}
	return c.ReadLine()
}

func (c *Console) StdinIsTTY() bool  { return c.in.IsTTY() }
func (c *Console) StdoutIsTTY() bool { return c.out.IsTTY() }
func (c *Console) StderrIsTTY() bool { return c.err.IsTTY() }

func (c *Console) Clear() error {
	if !c.StdoutIsTTY() {
		return nil
	}
	return c.Print("\u001b[2J\u001b[H")
}

// Prelude-style helpers corresponding to std.io.

func Print(args ...any) error    { return DefaultConsole().Print(args...) }
func Println(args ...any) error  { return DefaultConsole().Println(args...) }
func Eprint(args ...any) error   { return DefaultConsole().Eprint(args...) }
func Eprintln(args ...any) error { return DefaultConsole().Eprintln(args...) }
func ReadLine() (string, error)  { return DefaultConsole().ReadLine() }

func TryReadLine() (string, bool, error) {
	return DefaultConsole().TryReadLine()
}

func Prompt(message string) (string, error) {
	return DefaultConsole().Prompt(message)
}
