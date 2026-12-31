package repl

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/xmcpp/xmcpp/compiler/driver"
)

const (
	primaryPrompt      = "xmcpp> "
	continuationPrompt = "... "
)

// IsTerminal reports whether f is attached to an interactive terminal.
func IsTerminal(f *os.File) bool {
	if f == nil {
		return false
	}
	st, err := f.Stat()
	if err != nil {
		return false
	}
	return st.Mode()&os.ModeCharDevice != 0
}

// Run starts an interactive REPL on the process standard streams.
func Run(opts driver.Options) int {
	return RunWithIO(opts, os.Stdin, os.Stdout, os.Stderr, IsTerminal(os.Stdin))
}

// RunWithIO runs the REPL loop reading from in and writing results to out and
// errors to errw. When interactive is true prompts are written to out.
func RunWithIO(opts driver.Options, in io.Reader, out, errw io.Writer, interactive bool) int {
	sess, err := NewSession(opts, out, errw)
	if err != nil {
		fmt.Fprintf(errw, "error: cannot initialize REPL: %v\n", err)
		return 1
	}
	defer sess.Close()

	reader := bufio.NewReader(in)
	var buf strings.Builder

	for {
		if interactive {
			if buf.Len() == 0 {
				fmt.Fprint(out, primaryPrompt)
			} else {
				fmt.Fprint(out, continuationPrompt)
			}
		}
		line, readErr := reader.ReadString('\n')
		line = strings.TrimRight(line, "\r\n")
		if readErr != nil && line == "" {
			if buf.Len() > 0 {
				// EOF with pending incomplete input: report instead of hanging.
				text := strings.TrimSpace(buf.String())
				if text != "" {
					fmt.Fprintln(errw, "error: unexpected end of input")
				}
			}
			break
		}

		// Meta-commands are only recognized at the start of a fresh input.
		if buf.Len() == 0 {
			trimmed := strings.TrimSpace(line)
			if trimmed == "" {
				if readErr != nil {
					break
				}
				continue
			}
			if strings.HasPrefix(trimmed, ".") {
				outcome := sess.Eval(trimmed)
				if outcome.Exit {
					break
				}
				if readErr != nil {
					break
				}
				continue
			}
		}

		if buf.Len() > 0 {
			buf.WriteByte('\n')
		}
		buf.WriteString(line)
		cur := buf.String()
		if NeedsMore(cur) {
			if readErr != nil {
				fmt.Fprintln(errw, "error: unexpected end of input")
				break
			}
			continue
		}
		buf.Reset()
		if strings.TrimSpace(cur) == "" {
			if readErr != nil {
				break
			}
			continue
		}
		sess.Eval(cur)
		if readErr != nil {
			break
		}
	}
	return 0
}
