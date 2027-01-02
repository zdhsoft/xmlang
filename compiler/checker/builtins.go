package checker

import (
	"github.com/xmcpp/xmcpp/compiler/ast"
	"github.com/xmcpp/xmcpp/compiler/types"
)

func (c *Checker) checkMake(e *ast.CallExpr) *types.Type {
	if len(e.Args) < 1 || len(e.Args) > 2 {
		c.diagAt(e, "make expects a channel type and optional capacity")
	}
	var ct *types.Type
	if len(e.Args) >= 1 {
		if te, ok := e.Args[0].Value.(*ast.TypeExprNode); ok {
			ct = c.resolveTypeRefIn(c.mod, te.Type)
		} else {
			ct = c.checkExpr(e.Args[0].Value, false)
		}
	}
	if len(e.Args) == 2 {
		capT := c.checkExpr(e.Args[1].Value, false)
		if capT != nil && !capT.IsInteger() && capT.Kind != types.KindUnknown {
			c.diagAt(e.Args[1].Value, "channel capacity must be an integer")
		}
	}
	if ct == nil || ct.Kind != types.KindChan {
		c.diagAt(e, "make expects chan<T>")
		ct = types.Chan(types.Unknown, types.ChanBoth)
	}
	c.Info.Calls[e] = &CallInfo{Kind: CallBuiltin, Builtin: "make", Type: ct}
	c.Info.Types[e] = ct
	return ct
}

func (c *Checker) checkClose(e *ast.CallExpr) *types.Type {
	if len(e.Args) != 1 {
		c.diagAt(e, "close expects 1 argument, got %d", len(e.Args))
	}
	var t *types.Type
	if len(e.Args) == 1 {
		t = c.checkExpr(e.Args[0].Value, false)
		if t != nil && t.Kind != types.KindUnknown && t.Kind != types.KindChan {
			c.diagAt(e.Args[0].Value, "close expects a channel, got %s", t.String())
		}
		if t != nil && t.Kind == types.KindChan && t.ChanDir == types.ChanRecv {
			c.diagAt(e, "cannot close a receive-only channel")
		}
	}
	c.Info.Calls[e] = &CallInfo{Kind: CallBuiltin, Builtin: "close", Type: types.Void}
	c.Info.Types[e] = types.Void
	return types.Void
}

func (c *Checker) checkSelect(s *ast.SelectStmt) {
	for i := range s.Cases {
		cs := &s.Cases[i]
		if cs.Default {
			c.pushBlock(false)
			for _, st := range cs.Body {
				c.checkStmt(st)
			}
			c.popBlock()
			continue
		}
		ct := c.checkExpr(cs.Chan, false)
		if ct != nil && ct.Kind != types.KindUnknown && ct.Kind != types.KindChan {
			c.diagAt(cs.Chan, "select case requires a channel, got %s", ct.String())
		}
		if cs.Send {
			vt := c.checkExpr(cs.Value, false)
			if ct != nil && ct.Kind == types.KindChan && ct.Elem != nil && vt != nil {
				c.assignCheck(cs.Value, ct.Elem, "select send")
			}
		} else if cs.Value != nil {
			c.checkExpr(cs.Value, true)
		}
		c.pushBlock(false)
		if cs.Decl {
			el := types.Unknown
			if ct != nil && ct.Elem != nil {
				el = ct.Elem
			}
			if len(cs.Names) >= 1 {
				c.declareLocal(cs.Names[0], el, nil, false)
			}
			if len(cs.Names) >= 2 {
				c.declareLocal(cs.Names[1], types.Bool, nil, false)
			}
		}
		for _, st := range cs.Body {
			c.checkStmt(st)
		}
		c.popBlock()
	}
}

func mk(res *types.Type, params ...ParamInfo) []*FuncInfo {
	return []*FuncInfo{{Result: res, Params: params}}
}

func (c *Checker) stringMethods(name string) []*FuncInfo {
	switch name {
	case "length", "char_code_at", "code_point_at":
		if name == "length" {
			return mk(types.I32)
		}
		return mk(types.I32, ParamInfo{Name: "i", Type: types.I32})
	case "at", "char_at":
		return mk(types.String, ParamInfo{Name: "i", Type: types.I32})
	case "concat":
		return mk(types.String, ParamInfo{Name: "parts", Type: types.String})
	case "includes", "starts_with":
		return mk(types.Bool, ParamInfo{Name: "s", Type: types.String}, ParamInfo{Name: "pos", Type: types.I32})
	case "ends_with":
		return mk(types.Bool, ParamInfo{Name: "s", Type: types.String}, ParamInfo{Name: "end", Type: types.I32})
	case "index_of":
		return mk(types.I32, ParamInfo{Name: "s", Type: types.String}, ParamInfo{Name: "from", Type: types.I32})
	case "last_index_of":
		return mk(types.I32, ParamInfo{Name: "s", Type: types.String}, ParamInfo{Name: "from", Type: types.I32})
	case "locale_compare":
		return mk(types.I32, ParamInfo{Name: "other", Type: types.String})
	case "normalize":
		return mk(types.String, ParamInfo{Name: "form", Type: types.String})
	case "pad_start", "pad_end":
		return mk(types.String, ParamInfo{Name: "n", Type: types.I32}, ParamInfo{Name: "pad", Type: types.String})
	case "repeat":
		return mk(types.String, ParamInfo{Name: "n", Type: types.I32})
	case "replace", "replace_all":
		return mk(types.String, ParamInfo{Name: "old", Type: types.String}, ParamInfo{Name: "new", Type: types.String})
	case "slice":
		return mk(types.String, ParamInfo{Name: "start", Type: types.I32}, ParamInfo{Name: "end", Type: types.I32})
	case "substring":
		return mk(types.String, ParamInfo{Name: "start", Type: types.I32}, ParamInfo{Name: "end", Type: types.I32})
	case "split":
		return mk(types.Vector(types.String), ParamInfo{Name: "sep", Type: types.String}, ParamInfo{Name: "limit", Type: types.I32})
	case "to_lower_case", "to_upper_case", "to_locale_lower_case", "to_locale_upper_case",
		"trim", "trim_start", "trim_end", "to_well_formed", "to_string", "value_of":
		return mk(types.String)
	case "is_well_formed":
		return mk(types.Bool)
	}
	return nil
}

func (c *Checker) bufferMethods(name string) []*FuncInfo {
	switch name {
	case "length", "byte_length", "byte_offset":
		return mk(types.I32)
	case "at":
		return mk(types.Byte, ParamInfo{Name: "i", Type: types.I32})
	case "set":
		return mk(types.Void, ParamInfo{Name: "src", Type: types.Unknown}, ParamInfo{Name: "offset", Type: types.I32})
	case "compare":
		return mk(types.I32, ParamInfo{Name: "t", Type: types.Buffer})
	case "copy":
		return mk(types.I32, ParamInfo{Name: "t", Type: types.Buffer})
	case "equals":
		return mk(types.Bool, ParamInfo{Name: "o", Type: types.Buffer})
	case "fill":
		return mk(types.Buffer, ParamInfo{Name: "v", Type: types.Unknown})
	case "includes":
		return mk(types.Bool, ParamInfo{Name: "v", Type: types.Unknown})
	case "index_of", "last_index_of":
		return mk(types.I32, ParamInfo{Name: "v", Type: types.Unknown})
	case "subarray":
		return mk(types.Buffer, ParamInfo{Name: "start", Type: types.I32}, ParamInfo{Name: "end", Type: types.I32})
	case "reverse", "swap16", "swap32", "swap64":
		return mk(types.Buffer)
	case "to_string":
		return mk(types.String, ParamInfo{Name: "enc", Type: types.String}, ParamInfo{Name: "start", Type: types.I32}, ParamInfo{Name: "end", Type: types.I32})
	case "to_json":
		return mk(types.String)
	case "write":
		return mk(types.I32, ParamInfo{Name: "text", Type: types.String})
	case "utf8_slice", "hex_slice", "latin1_slice", "ascii_slice", "base64_slice", "base64url_slice", "ucs2_slice":
		return mk(types.String)
	case "utf8_write", "hex_write", "latin1_write", "ascii_write", "base64_write", "base64url_write", "ucs2_write":
		return mk(types.I32, ParamInfo{Name: "text", Type: types.String})
	case "read_int8", "read_uint8", "read_int16_be", "read_int16_le", "read_uint16_be", "read_uint16_le",
		"read_int32_be", "read_int32_le":
		return mk(types.I32)
	case "read_uint32_be", "read_uint32_le":
		return mk(types.U32)
	case "read_int64_be", "read_int64_le":
		return mk(types.I64)
	case "read_uint64_be", "read_uint64_le":
		return mk(types.U64)
	case "read_int_be", "read_int_le":
		return mk(types.I64, ParamInfo{Name: "off", Type: types.I32}, ParamInfo{Name: "n", Type: types.I32})
	case "read_uint_be", "read_uint_le":
		return mk(types.U64, ParamInfo{Name: "off", Type: types.I32}, ParamInfo{Name: "n", Type: types.I32})
	case "read_float_be", "read_float_le", "read_double_be", "read_double_le":
		return mk(types.F64)
	case "write_int8", "write_uint8", "write_int16_be", "write_int16_le", "write_uint16_be", "write_uint16_le",
		"write_int32_be", "write_int32_le":
		return mk(types.I32, ParamInfo{Name: "v", Type: types.I32})
	case "write_uint32_be", "write_uint32_le":
		return mk(types.I32, ParamInfo{Name: "v", Type: types.U32})
	case "write_int64_be", "write_int64_le":
		return mk(types.I32, ParamInfo{Name: "v", Type: types.I64})
	case "write_uint64_be", "write_uint64_le":
		return mk(types.I32, ParamInfo{Name: "v", Type: types.U64})
	case "write_int_be", "write_int_le":
		return mk(types.I32, ParamInfo{Name: "v", Type: types.I64}, ParamInfo{Name: "off", Type: types.I32}, ParamInfo{Name: "n", Type: types.I32})
	case "write_uint_be", "write_uint_le":
		return mk(types.I32, ParamInfo{Name: "v", Type: types.U64}, ParamInfo{Name: "off", Type: types.I32}, ParamInfo{Name: "n", Type: types.I32})
	case "write_float_be", "write_float_le", "write_double_be", "write_double_le":
		return mk(types.I32, ParamInfo{Name: "v", Type: types.F64})
	}
	return nil
}

func (c *Checker) chanMethods(name string) []*FuncInfo {
	switch name {
	case "size", "cap":
		return mk(types.I32)
	}
	return nil
}

func (c *Checker) checkStringStatic(e *ast.CallExpr, me *ast.MemberExpr) *types.Type {
	switch me.Name {
	case "from_char_code", "from_code_point":
		for _, a := range e.Args {
			c.checkExpr(a.Value, false)
		}
		c.Info.Calls[e] = &CallInfo{Kind: CallBuiltin, Builtin: "string." + me.Name, RecvExpr: me.X, Type: types.String}
		c.Info.Types[e] = types.String
		return types.String
	case "raw":
		for _, a := range e.Args {
			c.checkExpr(a.Value, false)
		}
		c.Info.Calls[e] = &CallInfo{Kind: CallBuiltin, Builtin: "string.raw", RecvExpr: me.X, Type: types.String}
		c.Info.Types[e] = types.String
		return types.String
	}
	return nil
}

func (c *Checker) checkBufferStatic(e *ast.CallExpr, me *ast.MemberExpr) *types.Type {
	res := types.Buffer
	switch me.Name {
	case "alloc", "alloc_unsafe", "alloc_unsafe_slow", "from", "concat", "copy_bytes_from", "transcode":
		res = types.Buffer
	case "compare", "byte_length", "string_length":
		res = types.I32
	case "is_buffer", "is_encoding", "is_ascii", "is_utf8", "is_latin1":
		res = types.Bool
	case "atob", "btoa":
		res = types.String
	case "pool_size", "max_length", "max_string_length", "inspect_max_bytes":
		res = types.I32
	default:
		return nil
	}
	args := make([]*types.Type, 0, len(e.Args))
	for _, a := range e.Args {
		args = append(args, c.checkExpr(a.Value, false))
	}
	c.Info.Calls[e] = &CallInfo{Kind: CallBuiltin, Builtin: "buffer." + me.Name, RecvExpr: me.X, Args: args, Type: res}
	c.Info.Types[e] = res
	return res
}
