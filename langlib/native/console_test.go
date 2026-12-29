package native

import (
	"bytes"
	"strings"
	"testing"
)

func newTestConsole(input string) (*Console, *bytes.Buffer, *bytes.Buffer) {
	out := &bytes.Buffer{}
	errBuf := &bytes.Buffer{}
	in := NewConsoleFileRW("stdin", strings.NewReader(input), nil)
	stdout := NewConsoleFileRW("stdout", nil, out)
	stderr := NewConsoleFileRW("stderr", nil, errBuf)
	return NewConsole(in, stdout, stderr), out, errBuf
}

func TestPrintAndPrintln(t *testing.T) {
	c, out, _ := newTestConsole("")
	if err := c.Print("hello ", "xmcpp"); err != nil {
		t.Fatal(err)
	}
	if err := c.Println("sum=", 3); err != nil {
		t.Fatal(err)
	}
	if err := c.Println(); err != nil {
		t.Fatal(err)
	}
	want := "hello xmcppsum=3\n\n"
	if out.String() != want {
		t.Fatalf("stdout = %q, want %q", out.String(), want)
	}
}

func TestEprintlnWritesStderr(t *testing.T) {
	c, out, errBuf := newTestConsole("")
	if err := c.Eprintln("warn"); err != nil {
		t.Fatal(err)
	}
	if out.Len() != 0 {
		t.Fatalf("stdout should stay empty, got %q", out.String())
	}
	if errBuf.String() != "warn\n" {
		t.Fatalf("stderr = %q", errBuf.String())
	}
}

func TestReadLineStripsNewline(t *testing.T) {
	c, _, _ := newTestConsole("alice\nbob\r\n")
	got, err := c.ReadLine()
	if err != nil {
		t.Fatal(err)
	}
	if got != "alice" {
		t.Fatalf("first line = %q", got)
	}
	got, err = c.ReadLine()
	if err != nil {
		t.Fatal(err)
	}
	if got != "bob" {
		t.Fatalf("second line = %q", got)
	}
	line, ok, err := c.TryReadLine()
	if err != nil {
		t.Fatal(err)
	}
	if ok || line != "" {
		t.Fatalf("EOF TryReadLine = (%q, %v)", line, ok)
	}
	got, err = c.ReadLine()
	if err != nil {
		t.Fatal(err)
	}
	if got != "" {
		t.Fatalf("EOF ReadLine = %q", got)
	}
}

func TestReadLineWithoutTrailingNewline(t *testing.T) {
	c, _, _ := newTestConsole("last")
	got, err := c.ReadLine()
	if err != nil {
		t.Fatal(err)
	}
	if got != "last" {
		t.Fatalf("got %q", got)
	}
}

func TestPromptWritesMessageThenReads(t *testing.T) {
	c, out, _ := newTestConsole("rex\n")
	got, err := c.Prompt("name: ")
	if err != nil {
		t.Fatal(err)
	}
	if got != "rex" {
		t.Fatalf("prompt result = %q", got)
	}
	if out.String() != "name: " {
		t.Fatalf("prompt output = %q", out.String())
	}
}

func TestStandardStreamCloseIsNoop(t *testing.T) {
	f := StdOut()
	f.Close()
	if _, err := f.Write(""); err != nil {
		t.Fatalf("stdout close should be a no-op: %v", err)
	}
}

func TestClosedRedirectedStreamRejectsWrite(t *testing.T) {
	buf := &bytes.Buffer{}
	f := NewConsoleFileRW("mem", nil, buf)
	f.Close()
	if _, err := f.Write("x"); err == nil {
		t.Fatal("expected write on closed stream to fail")
	}
}

func TestErrorTypes(t *testing.T) {
	e := NewError("boom")
	if e.Code() != 0 || e.Message() != "boom" {
		t.Fatalf("Error = %+v", e)
	}
	ioe := NewIoError(9, "closed")
	if ioe.Code() != 9 || ioe.Error() != "closed" {
		t.Fatalf("IoError = %+v", ioe)
	}
}
