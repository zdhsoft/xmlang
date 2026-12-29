package native

import "fmt"

// Error is the standard xmcpp error type (code 0).
type Error struct {
	Msg string
}

func (e *Error) Code() int       { return 0 }
func (e *Error) Message() string { return e.Msg }
func (e *Error) Error() string   { return e.Msg }

func NewError(message string) *Error {
	return &Error{Msg: message}
}

// IoError is thrown/returned by console and stream operations.
type IoError struct {
	C   int
	Msg string
}

func (e *IoError) Code() int       { return e.C }
func (e *IoError) Message() string { return e.Msg }
func (e *IoError) Error() string   { return e.Msg }

func NewIoError(code int, message string) *IoError {
	return &IoError{C: code, Msg: message}
}

func wrapIO(op, name string, err error) *IoError {
	if err == nil {
		return nil
	}
	if ioErr, ok := err.(*IoError); ok {
		return ioErr
	}
	return NewIoError(1, fmt.Sprintf("%s %s: %v", op, name, err))
}
