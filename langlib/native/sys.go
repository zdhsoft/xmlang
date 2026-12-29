package native

import (
	"bufio"
	"io"
	"os"
	"strings"
)

const (
	StdinFd  = 0
	StdoutFd = 1
	StderrFd = 2
)

func SysStdin() int  { return StdinFd }
func SysStdout() int { return StdoutFd }
func SysStderr() int { return StderrFd }

func fileForFd(fd int) (*os.File, string, error) {
	switch fd {
	case StdinFd:
		return os.Stdin, "/dev/stdin", nil
	case StdoutFd:
		return os.Stdout, "/dev/stdout", nil
	case StderrFd:
		return os.Stderr, "/dev/stderr", nil
	default:
		return nil, "", NewIoError(9, "bad file descriptor")
	}
}

func writeAll(w io.Writer, data string) (int, error) {
	buf := []byte(data)
	written := 0
	for written < len(buf) {
		n, err := w.Write(buf[written:])
		written += n
		if err != nil {
			return written, err
		}
		if n == 0 {
			return written, io.ErrShortWrite
		}
	}
	return written, nil
}

// SysWrite writes UTF-8 bytes to a standard fd.
func SysWrite(fd int, data string) (int, error) {
	f, name, err := fileForFd(fd)
	if err != nil {
		return 0, err
	}
	n, err := writeAll(f, data)
	if err != nil {
		return n, wrapIO("write", name, err)
	}
	return n, nil
}

func isTTYFile(f *os.File) bool {
	if f == nil {
		return false
	}
	info, err := f.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice != 0
}

func SysIsATTY(fd int) bool {
	f, _, err := fileForFd(fd)
	if err != nil {
		return false
	}
	return isTTYFile(f)
}

func SysFlush(fd int) error {
	_, _, err := fileForFd(fd)
	return err
}

func SysArgs() []string {
	return append([]string(nil), os.Args...)
}

func SysExit(code int) {
	os.Exit(code)
}

func stripEOL(s string) string {
	s = strings.TrimSuffix(s, "\n")
	s = strings.TrimSuffix(s, "\r")
	return s
}

func readLine(r *bufio.Reader) (string, bool, error) {
	line, err := r.ReadString('\n')
	if err != nil {
		if err == io.EOF {
			if line == "" {
				return "", false, nil
			}
			return stripEOL(line), true, nil
		}
		return "", false, err
	}
	return stripEOL(line), true, nil
}
