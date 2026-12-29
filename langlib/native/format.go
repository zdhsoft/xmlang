package native

import (
	"fmt"
	"strconv"
	"strings"
)

// Char is an xmcpp char: a Unicode code point printed as a character, not a number.
type Char rune

// FormatValue converts a printable value to its xmcpp string form.
// nil becomes "nil". User types may implement fmt.Stringer, matching to_string().
func FormatValue(v any) string {
	if v == nil {
		return "nil"
	}
	switch x := v.(type) {
	case string:
		return x
	case bool:
		if x {
			return "true"
		}
		return "false"
	case int:
		return strconv.Itoa(x)
	case int8:
		return strconv.FormatInt(int64(x), 10)
	case int16:
		return strconv.FormatInt(int64(x), 10)
	case int32:
		return strconv.FormatInt(int64(x), 10)
	case int64:
		return strconv.FormatInt(x, 10)
	case uint:
		return strconv.FormatUint(uint64(x), 10)
	case uint8:
		return strconv.FormatUint(uint64(x), 10)
	case uint16:
		return strconv.FormatUint(uint64(x), 10)
	case uint32:
		return strconv.FormatUint(uint64(x), 10)
	case uint64:
		return strconv.FormatUint(x, 10)
	case float32:
		return strconv.FormatFloat(float64(x), 'g', -1, 32)
	case float64:
		return strconv.FormatFloat(x, 'g', -1, 64)
	case Char:
		return string(rune(x))
	case fmt.Stringer:
		return x.String()
	default:
		return fmt.Sprint(v)
	}
}

// JoinValues concatenates arguments in order with no extra spaces.
// This matches the xmcpp println/print specification.
func JoinValues(args ...any) string {
	if len(args) == 0 {
		return ""
	}
	if len(args) == 1 {
		return FormatValue(args[0])
	}
	var b strings.Builder
	for _, a := range args {
		b.WriteString(FormatValue(a))
	}
	return b.String()
}
