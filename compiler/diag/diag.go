// Package diag provides source diagnostics shared by compiler phases.
package diag

import (
	"fmt"
	"sort"
	"strings"

	"github.com/zdhsoft/xmutilsgo/xm"
)

// Severity is the diagnostic level.
type Severity int

const (
	Error Severity = iota
	Warning
)

func (s Severity) String() string {
	if s == Warning {
		return "warning"
	}
	return "error"
}

// Diagnostic is one compiler message with a source location.
type Diagnostic struct {
	File     string
	Line     int
	Col      int
	Severity Severity
	Message  string
}

func (d Diagnostic) String() string {
	loc := d.File
	if d.Line > 0 {
		loc = xm.StringCat(loc, ":", xm.I(d.Line))
		if d.Col > 0 {
			loc = xm.StringCat(loc, ":", xm.I(d.Col))
		}
	}
	if loc == "" {
		return xm.StringCat(d.Severity.String(), ": ", d.Message)
	}
	return xm.StringCat(loc, ": ", d.Severity.String(), ": ", d.Message)
}

// List collects diagnostics in source order.
type List struct {
	Items            []Diagnostic
	WarningsAsErrors bool
}

func (l *List) Error(file string, line, col int, msg string) {
	l.Items = append(l.Items, Diagnostic{File: file, Line: line, Col: col, Severity: Error, Message: msg})
}

func (l *List) Errorf(file string, line, col int, format string, args ...any) {
	l.Error(file, line, col, fmt.Sprintf(format, args...))
}

func (l *List) Warn(file string, line, col int, msg string) {
	sev := Warning
	if l.WarningsAsErrors {
		sev = Error
	}
	l.Items = append(l.Items, Diagnostic{File: file, Line: line, Col: col, Severity: sev, Message: msg})
}

func (l *List) HasErrors() bool {
	for _, d := range l.Items {
		if d.Severity == Error {
			return true
		}
	}
	return false
}

func (l *List) Len() int { return len(l.Items) }

func (l *List) Sorted() []Diagnostic {
	out := append([]Diagnostic(nil), l.Items...)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].File != out[j].File {
			return out[i].File < out[j].File
		}
		if out[i].Line != out[j].Line {
			return out[i].Line < out[j].Line
		}
		return out[i].Col < out[j].Col
	})
	return out
}

func (l *List) String() string {
	var b strings.Builder
	for _, d := range l.Sorted() {
		b.WriteString(d.String())
		b.WriteByte('\n')
	}
	return b.String()
}
