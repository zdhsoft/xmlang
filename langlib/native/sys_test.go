package native

import "testing"

func TestSysStdFds(t *testing.T) {
	if SysStdin() != 0 || SysStdout() != 1 || SysStderr() != 2 {
		t.Fatalf("unexpected standard fds: %d %d %d", SysStdin(), SysStdout(), SysStderr())
	}
}

func TestSysArgsCopiesProcessArgs(t *testing.T) {
	args := SysArgs()
	if len(args) == 0 {
		t.Fatal("expected at least argv[0]")
	}
	args[0] = "mutated"
	if SysArgs()[0] == "mutated" {
		t.Fatal("SysArgs should return a copy")
	}
}

func TestStripEOL(t *testing.T) {
	if stripEOL("a\n") != "a" || stripEOL("a\r\n") != "a" || stripEOL("a") != "a" {
		t.Fatal("stripEOL mismatch")
	}
}
