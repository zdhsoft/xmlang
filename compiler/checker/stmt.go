package checker

import (
	"github.com/xmcpp/xmcpp/compiler/ast"
	"github.com/xmcpp/xmcpp/compiler/types"
)

func IsOptional(t *types.Type) bool {
	return t != nil && t.Kind == types.KindOptional
}

// checkStmt checks a statement inside the current function/block context.
func (c *Checker) checkStmt(stmt ast.Stmt) {
	if stmt == nil {
		return
	}
	switch s := stmt.(type) {
	case *ast.EmptyStmt:
	case *ast.BlockStmt:
		c.pushBlock(false)
		if c.curBlock != nil {
			c.curBlock.Breakable = true
		}
		for _, inner := range s.Stmts {
			c.checkStmt(inner)
		}
		c.popBlock()
	case *ast.ExprStmt:
		c.checkExpr(s.X, false)
	case *ast.DeclStmt:
		c.checkLocalDecl(s)
	case *ast.LabeledStmt:
		if s.Label != "" && c.curBlock != nil {
			c.curBlock.Label = s.Label
		}
		c.checkStmt(s.Stmt)
	case *ast.IfStmt:
		c.checkIf(s)
	case *ast.WhileStmt:
		c.pushBlock(false)
		ct := c.checkExpr(s.Cond, false)
		if ct != nil && !ct.IsTruthy() && ct.Kind != types.KindUnknown {
			c.diagAt(s.Cond, "condition of while must be bool or a nullable reference, got %s", ct.String())
		}
		c.loop++
		c.checkStmt(s.Body)
		c.loop--
		c.popBlock()
	case *ast.DoWhileStmt:
		c.pushBlock(false)
		c.loop++
		c.checkStmt(s.Body)
		ct := c.checkExpr(s.Cond, false)
		if ct != nil && !ct.IsTruthy() && ct.Kind != types.KindUnknown {
			c.diagAt(s.Cond, "condition of do-while must be bool or a nullable reference, got %s", ct.String())
		}
		c.loop--
		c.popBlock()
	case *ast.ForStmt:
		c.pushBlock(false)
		if s.Init != nil {
			c.checkStmt(s.Init)
		}
		if s.Cond != nil {
			ct := c.checkExpr(s.Cond, false)
			if ct != nil && !ct.IsTruthy() && ct.Kind != types.KindUnknown {
				c.diagAt(s.Cond, "condition of for must be bool or a nullable reference, got %s", ct.String())
			}
		}
		if s.Step != nil {
			c.checkExpr(s.Step, false)
		}
		c.loop++
		c.checkStmt(s.Body)
		c.loop--
		c.popBlock()
	case *ast.RangeForStmt:
		c.checkRangeFor(s)
	case *ast.SwitchStmt:
		c.checkSwitch(s)
	case *ast.BreakStmt:
		if !c.hasBreakTarget(s.Label) {
			if s.Label != "" {
				c.diagAt(s, "break label %q not found", s.Label)
			} else {
				c.diagAt(s, "break outside loop, switch or block")
			}
		}
	case *ast.ContinueStmt:
		if c.loop == 0 {
			c.diagAt(s, "continue outside loop")
		}
	case *ast.OutStmt:
		if !c.hasOutTarget(s.Label) {
			if s.Label != "" {
				c.diagAt(s, "out label %q not found", s.Label)
			} else {
				c.diagAt(s, "out outside block")
			}
		}
	case *ast.ReturnStmt:
		c.checkReturn(s)
	case *ast.DeferStmt:
		c.checkExpr(s.X, false)
		c.deferCount++
	case *ast.YieldStmt:
		c.diagAt(s, "yield is not supported")
	case *ast.SendStmt:
		ct := c.checkExpr(s.Chan, false)
		vt := c.checkExpr(s.Value, false)
		if ct != nil && ct.Kind != types.KindUnknown && ct.Kind != types.KindChan {
			c.diagAt(s.Chan, "send requires a channel, got %s", ct.String())
		}
		if ct != nil && ct.Kind == types.KindChan {
			if ct.ChanDir == types.ChanRecv {
				c.diagAt(s, "cannot send to receive-only channel")
			}
			if ct.Elem != nil && vt != nil {
				c.assignCheck(s.Value, ct.Elem, "channel send")
			}
		}
	case *ast.GoStmt:
		c.checkExpr(s.Call, false)
		if _, ok := s.Call.(*ast.CallExpr); !ok {
			c.diagAt(s, "go requires a function call")
		}
	case *ast.SelectStmt:
		c.checkSelect(s)
	case *ast.ThrowStmt:
		if s.X == nil {
			if !c.inCatch {
				c.diagAt(s, "rethrow without an active catch block")
			}
			return
		}
		t := c.checkExpr(s.X, false)
		if t != nil && !t.IsReference() && t.Kind != types.KindNil && t.Kind != types.KindUnknown {
			c.diagAt(s.X, "only reference values can be thrown, got %s", t.String())
		}
	case *ast.TryStmt:
		c.checkTry(s)
	case *ast.DestructureStmt:
		c.checkDestructure(s)
	}
}

// hasBreakTarget reports whether a `break` (or labeled `break label`) has a
// valid enclosing target from the current point.
func (c *Checker) hasBreakTarget(label string) bool {
	if label != "" {
		// `break label;` is syntax parsed for completeness, but the language
		// spec states `break` never takes a label; only `out label;` does.
		c.diagAt(nil, "break cannot take a label; use `out %s;` to exit a labeled block", label)
		return true
	}
	if c.loop > 0 || c.switchL > 0 {
		return true
	}
	for b := c.curBlock; b != nil; b = b.Parent {
		if b == nil {
			break
		}
		if b.Breakable || b.BreakOnly {
			return true
		}
		if b.IsFunc {
			break
		}
	}
	return false
}

// hasOutTarget reports whether an `out` (or labeled `out label`) has a valid
// enclosing block from the current point.
func (c *Checker) hasOutTarget(label string) bool {
	if label != "" {
		for b := c.curBlock; b != nil; b = b.Parent {
			if b.Label == label {
				return true
			}
		}
		return false
	}
	// Walk lexical scopes outward. The innermost scope is an explicit `{}`
	// block (already pushed by checkStmt), so its Breakable flag is the
	// nearest `out` target. Function and loop/switch implicit scopes are not
	// out targets unless flagged Breakable.
	for b := c.curBlock; b != nil; b = b.Parent {
		if b.IsFunc {
			break
		}
		if b.Breakable {
			return true
		}
	}
	return false
}

func (c *Checker) blockDepth() int {
	d := 0
	for b := c.curBlock; b != nil; b = b.Parent {
		if b.IsFunc {
			break
		}
		d++
	}
	return d
}

func (c *Checker) checkLocalDecl(s *ast.DeclStmt) {
	switch d := s.Decl.(type) {
	case *ast.VarDecl:
		c.checkLocalVar(d)
	case *ast.TypeAliasDecl:
		t := c.resolveTypeRefIn(c.mod, d.Target)
		c.Info.TypeAliases[d] = t
		c.mod.Types[d.Name] = &TypeDef{Kind: "alias", Name: d.Name, Mod: c.mod, Sem: t, AliasTarget: t}
	case *ast.FuncDecl:
		fi := c.declareFunc(c.mod, nil, d)
		c.resolveFuncSig(c.mod, nil, d, d.TypeParams)
		if c.curBlock != nil {
			c.curBlock.Vars[d.Name] = &VarInfo{Name: d.Name, Type: types.FuncType(methodTypes(fi), fi.Result), Func: fi}
		}
		c.checkFuncBody(fi)
	case *ast.ClassDecl:
		c.declareClass(c.mod, d)
		td := c.mod.Types[d.Name]
		// Resolve fields/methods for the local class.
		for _, f := range d.Fields {
			ft := c.resolveTypeRefIn(c.mod, f.Type)
			fi := &FieldInfo{Name: f.Name, Type: ft, Access: f.Access, Decl: f, Owner: td, Tags: f.Tags}
			td.OwnFields = append(td.OwnFields, fi)
			c.Info.Fields[f] = fi
		}
		c.checkClassBodies(td)
	case *ast.EnumDecl:
		c.declareEnum(c.mod, d)
		td := c.mod.Types[d.Name]
		c.fillEnumMembers(c.mod, td, d)
	case *ast.ImportDecl:
	}
}

// checkValue checks an expression that is being assigned to a value of the
// given type. Brace initialization lists receive the destination type as an
// inference hint so that `vector<i32> v = {1, 2, 3}` and map literals resolve
// to the declared container type.
func (c *Checker) checkValue(node ast.Expr, hint *types.Type) *types.Type {
	if il, ok := node.(*ast.InitListExpr); ok {
		if t, ok := c.Info.Types[il]; ok && t != nil {
			return t
		}
		return c.checkInitList(il, hint)
	}
	return c.checkExpr(node, hint != nil && hint.Kind != types.KindUnknown)
}

func (c *Checker) checkLocalVar(d *ast.VarDecl) {
	var declared *types.Type
	if d.Type != nil {
		declared = c.resolveTypeRefIn(c.mod, d.Type)
	}
	var initT *types.Type
	if d.Init != nil {
		initT = c.checkValue(d.Init, declared)
	}
	vt := declared
	if vt == nil {
		// No declared type: infer from the initializer.
		if initT != nil {
			vt = initT
		} else {
			vt = types.Unknown
		}
	} else if vt.Kind != types.KindUnknown && d.Init != nil {
		c.assignCheck(d.Init, declared, "variable "+d.Name)
	}
	if vt == nil {
		vt = types.Unknown
	}
	if vt.Kind == types.KindNil {
		vt = types.Unknown
	}
	// `const` with constant initializer: evaluate eagerly.
	_ = d.Const
	c.declareLocal(d.Name, vt, d, d.Const)
}

func (c *Checker) checkIf(s *ast.IfStmt) {
	c.pushBlock(false)
	defer c.popBlock()
	if s.Init != nil {
		var declared *types.Type
		if s.Init.Type != nil {
			declared = c.resolveTypeRefIn(c.mod, s.Init.Type)
		}
		var condT *types.Type
		if s.Init.Init == s.Cond && s.Cond != nil {
			condT = c.checkExpr(s.Cond, declared != nil)
		} else {
			condT = c.checkExpr(s.Cond, false)
		}
		vt := declared
		unwrap := false
		if vt == nil && condT != nil {
			if s.Init.Auto && IsOptional(condT) && condT.Elem != nil {
				vt = condT.Elem
				unwrap = true
			} else {
				vt = condT
			}
		} else if s.Init.Auto && condT != nil && IsOptional(condT) && condT.Elem != nil {
			vt = condT.Elem
			unwrap = true
		}
		if vt == nil {
			vt = types.Unknown
		}
		vi := c.declareLocal(s.Init.Name, vt, s.Init, false)
		vi.ImplicitThis = unwrap
		if s.Init.Init != nil && s.Init.Init != s.Cond && declared != nil {
			c.assignCheck(s.Init.Init, declared, "condition variable "+s.Init.Name)
		}
		if condT != nil && !condT.IsTruthy() && !unwrap && condT.Kind != types.KindUnknown && !IsOptional(condT) {
			c.diagAt(s.Cond, "condition of if must be bool or a nullable reference, got %s", condT.String())
		}
	} else if s.Cond != nil {
		condT := c.checkExpr(s.Cond, false)
		if condT != nil && !condT.IsTruthy() && condT.Kind != types.KindUnknown {
			c.diagAt(s.Cond, "condition of if must be bool or a nullable reference, got %s", condT.String())
		}
	}
	c.pushBlock(false)
	c.checkStmt(s.Then)
	c.popBlock()
	if s.Else != nil {
		c.pushBlock(false)
		c.checkStmt(s.Else)
		c.popBlock()
	}
}

func (c *Checker) checkRangeFor(s *ast.RangeForStmt) {
	it := c.checkExpr(s.Iterable, false)
	ri := &RangeInfo{Iterable: it}
	if it == nil {
		it = types.Unknown
		ri.Iterable = it
	}
	elemT := it
	switch it.Kind {
	case types.KindRange:
		ri.Kind = "range"
		ri.Elem = it.Elem
		elemT = it.Elem
	case types.KindVector, types.KindArray, types.KindSet:
		ri.Kind = kindName(it.Kind)
		ri.Elem = it.Elem
		elemT = it.Elem
	case types.KindMap:
		ri.Kind = "map"
		ri.KeyType = it.Key
		ri.ValType = it.Val
		elemT = c.mapEntryType(it.Key, it.Val)
	case types.KindString:
		ri.Kind = "string"
		ri.Elem = types.String
		elemT = types.String
	case types.KindBuffer:
		ri.Kind = "buffer"
		ri.Elem = types.Byte
		elemT = types.Byte
	case types.KindChan:
		ri.Kind = "chan"
		ri.Elem = it.Elem
		elemT = it.Elem
	case types.KindEnum:
		ri.Kind = "enum"
		ri.Elem = it
		ri.Enum = c.typeDefOf(it)
		elemT = it
	case types.KindType:
		if td := c.typeDefOf(it.Elem); td != nil && td.Kind == "enum" && td.Sem != nil {
			ri.Kind = "enum"
			ri.Elem = td.Sem
			ri.Enum = td
			elemT = td.Sem
		} else {
			c.diagAt(s.Iterable, "cannot iterate over a value of type %s", it.String())
			elemT = types.Unknown
		}
	case types.KindUnknown:
		ri.Kind = "unknown"
		ri.Elem = types.Unknown
		elemT = types.Unknown
	default:
		if IsOptional(it) {
			ri.Kind = "optional"
			ri.Elem = it.Elem
			elemT = it.Elem
		} else {
			c.diagAt(s.Iterable, "cannot iterate over a value of type %s", it.String())
			elemT = types.Unknown
		}
	}
	c.pushBlock(false)
	if len(s.Names) > 0 {
		var names []*VarInfo
		for i, n := range s.Names {
			nt := types.Unknown
			if it.Kind == types.KindMap {
				if i == 0 {
					nt = it.Key
				} else if i == 1 {
					nt = it.Val
				}
			} else if i == 0 {
				nt = elemT
			}
			vi := c.declareLocal(n, nt, nil, false)
			names = append(names, vi)
		}
		ri.Names = names
	} else if s.Decl != nil {
		declT := elemT
		if s.Decl.Type != nil {
			declT = c.resolveTypeRefIn(c.mod, s.Decl.Type)
		}
		if declT == nil || declT.Kind == types.KindUnknown {
			declT = elemT
		}
		if declT == nil {
			declT = types.Unknown
		}
		vi := c.declareLocal(s.Decl.Name, declT, s.Decl, false)
		ri.DeclVar = vi
	}
	c.Info.RangeVars[s] = ri
	c.loop++
	c.checkStmt(s.Body)
	c.loop--
	c.popBlock()
}

func kindName(k types.Kind) string {
	switch k {
	case types.KindVector:
		return "vector"
	case types.KindArray:
		return "array"
	case types.KindSet:
		return "set"
	case types.KindMap:
		return "map"
	case types.KindString:
		return "string"
	case types.KindEnum:
		return "enum"
	case types.KindRange:
		return "range"
	case types.KindOptional:
		return "optional"
	}
	return "unknown"
}

func (c *Checker) mapEntryType(k, v *types.Type) *types.Type {
	if k == nil {
		k = types.Unknown
	}
	if v == nil {
		v = types.Unknown
	}
	td := &TypeDef{
		Kind: "struct",
		Name: "map_entry",
		OwnFields: []*FieldInfo{
			{Name: "key", Type: k, Index: 0, Access: "public"},
			{Name: "value", Type: v, Index: 1, Access: "public"},
		},
		AllFields: []*FieldInfo{
			{Name: "key", Type: k, Index: 0, Access: "public"},
			{Name: "value", Type: v, Index: 1, Access: "public"},
		},
		Methods:      map[string][]*FuncInfo{},
		StaticFields: map[string]*VarInfo{},
	}
	td.OwnFields[0].Owner = td
	td.OwnFields[1].Owner = td
	td.AllFields[0].Owner = td
	td.AllFields[1].Owner = td
	sem := &types.Type{Kind: types.KindStruct, Name: "map_entry", DeclType: td}
	td.Sem = sem
	return sem
}

func (c *Checker) checkSwitch(s *ast.SwitchStmt) {
	c.pushBlock(false)
	defer c.popBlock()
	var st *types.Type
	if s.Init != nil {
		var declared *types.Type
		if s.Init.Type != nil {
			declared = c.resolveTypeRefIn(c.mod, s.Init.Type)
		}
		initT := c.checkExpr(s.Init.Init, declared != nil)
		vt := declared
		unwrap := false
		if (vt == nil || vt.Kind == types.KindUnknown) && initT != nil {
			if s.Init.Auto && IsOptional(initT) && initT.Elem != nil {
				vt = initT.Elem
				unwrap = true
			} else {
				vt = initT
			}
		}
		if vt == nil {
			vt = types.Unknown
		}
		vi := c.declareLocal(s.Init.Name, vt, s.Init, false)
		vi.ImplicitThis = unwrap
		st = vt
		if s.Expr != s.Init.Init {
			st = c.checkExpr(s.Expr, false)
		}
	} else {
		st = c.checkExpr(s.Expr, false)
	}
	if st == nil {
		st = types.Unknown
	}
	if st.Kind != types.KindUnknown && !st.IsInteger() && st.Kind != types.KindEnum && st.Kind != types.KindString {
		c.diagAt(s.Expr, "switch expression must be integer, enum or string, got %s", st.String())
	}
	var cases []SwitchCaseInfo
	seen := map[string]bool{}
	hasDefault := false
	for i := range s.Cases {
		cl := &s.Cases[i]
		ci := SwitchCaseInfo{}
		if cl.Default {
			if hasDefault {
				c.diagAt(cl, "duplicate default clause in switch")
			}
			hasDefault = true
			cl.Exprs = nil
		} else {
			for _, e := range cl.Exprs {
				et := c.checkExpr(e, true)
				if st.Kind == types.KindString {
					sv, ok := c.constString(e)
					if ok {
						key := "s" + sv
						if seen[key] {
							c.diagAt(e, "duplicate switch case value %q", sv)
						}
						seen[key] = true
						ci.IsStr = true
						ci.StrVals = append(ci.StrVals, sv)
						continue
					}
				}
				if v, ok := c.constInt(e); ok {
					key := "i" + string(rune('0')) + intToKey(v)
					if st.Kind == types.KindEnum {
						key = "e" + intToKey(v)
					}
					if seen[key] {
						c.diagAt(e, "duplicate switch case value %d", v)
					}
					seen[key] = true
					ci.Values = append(ci.Values, v)
				} else if et != nil && st.Kind != types.KindUnknown && et.Kind != types.KindUnknown && !types.Equal(et, st) && !c.compatible(et, st) {
					c.diagAt(e, "case value type %s does not match switch type %s", et.String(), st.String())
				}
			}
		}
		cases = append(cases, ci)
		c.pushBlock(false)
		if c.curBlock != nil {
			c.curBlock.Breakable = true
		}
		c.switchL++
		for _, bs := range cl.Body {
			c.checkStmt(bs)
		}
		c.switchL--
		c.popBlock()
	}
	c.Info.SwitchCases[s] = cases
}

func intToKey(v int64) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	var buf [24]byte
	n := len(buf)
	x := v
	if x < 0 {
		x = -x
	}
	for x > 0 {
		n--
		buf[n] = byte('0' + x%10)
		x /= 10
	}
	if neg {
		n--
		buf[n] = '-'
	}
	return string(buf[n:])
}

func (c *Checker) checkReturn(s *ast.ReturnStmt) {
	if c.lambdaStack > 0 {
		// Lambda return types are checked against the lambda signature.
		if s.Value != nil {
			c.checkExpr(s.Value, false)
		}
		return
	}
	fn := c.curFunc
	if fn == nil {
		// Inside a lambda or a class field initializer: return type is lambda's.
		if c.curType != nil && c.curBlock != nil {
			// Passive function context for field initializers: ignore.
			return
		}
		c.diagAt(s, "return outside function")
		return
	}
	res := fn.Result
	if res == nil {
		res = types.Void
	}
	if len(s.Multi) > 0 {
		if res.Kind != types.KindTuple {
			c.diagAt(s, "function %q does not return multiple values", fn.Name)
			return
		}
		if len(res.TupleElems) != len(s.Multi) {
			c.diagAt(s, "return arity mismatch: expected %d values, got %d", len(res.TupleElems), len(s.Multi))
		}
		for i, e := range s.Multi {
			if i < len(res.TupleElems) {
				c.assignCheck(e, res.TupleElems[i], "return value")
			} else {
				c.checkExpr(e, false)
			}
		}
		return
	}
	if s.Value == nil {
		if res.Kind != types.KindVoid && res.Kind != types.KindUnknown {
			c.diagAt(s, "missing return value in function %q returning %s", fn.Name, res.String())
		}
		return
	}
	if res.Kind == types.KindVoid {
		c.diagAt(s, "function %q returning void cannot return a value", fn.Name)
		c.checkExpr(s.Value, false)
		return
	}
	c.assignCheck(s.Value, res, "return value")
}

func (c *Checker) checkTry(s *ast.TryStmt) {
	c.pushBlock(false)
	c.checkStmt(s.Body)
	c.popBlock()
	sawAll := false
	for i := range s.Catches {
		cc := &s.Catches[i]
		if cc.All {
			if sawAll || i != len(s.Catches)-1 {
				c.diagAt(cc, "catch (...) must be the last catch clause")
			}
			sawAll = true
		}
		c.pushBlock(false)
		if cc.Type != nil {
			ct := c.resolveTypeRefIn(c.mod, cc.Type)
			c.Info.CatchTypes[cc] = ct
			if cc.Name != "" {
				c.declareLocal(cc.Name, ct, nil, false)
			}
		}
		prev := c.inCatch
		c.inCatch = true
		c.checkStmt(cc.Body)
		c.inCatch = prev
		c.popBlock()
	}
	if s.Finally != nil {
		c.pushBlock(false)
		c.checkStmt(s.Finally)
		c.popBlock()
	}
}

func (c *Checker) checkDestructure(s *ast.DestructureStmt) {
	vt := c.checkExpr(s.Value, false)
	if vt == nil {
		vt = types.Unknown
	}
	var vars []*VarInfo
	if s.Object {
		for i, name := range s.Names {
			field := name
			if i < len(s.Fields) {
				field = s.Fields[i]
			}
			ft := types.Unknown
			if vt.Kind == types.KindMap {
				ft = vt.Val
				if ft == nil {
					ft = types.Unknown
				}
			} else if td := c.typeDefOf(vt); td != nil {
				if fi := findField(td, field); fi != nil {
					ft = fi.Type
				} else {
					c.diagAt(s, "type %s has no field %q", vt.String(), field)
				}
			} else if vt.Kind != types.KindUnknown {
				c.diagAt(s, "cannot destructure type %s by field name", vt.String())
			}
			var vi *VarInfo
			if s.Assign {
				vi = c.lookupAssignVar(name)
				if vi == nil {
					c.diagAt(s, "assignment to undeclared variable %q", name)
					vi = &VarInfo{Name: name, Type: ft}
				} else {
					c.checkAssignableTarget(vi, s)
				}
			} else {
				vi = c.declareLocal(name, ft, nil, s.Const)
			}
			vars = append(vars, vi)
		}
	} else {
		elemTypes := c.tupleElems(vt)
		if vt.Kind == types.KindTuple {
			if len(elemTypes) != len(s.Names) {
				c.diagAt(s, "destructuring arity mismatch: expected %d values, got %d", len(elemTypes), len(s.Names))
			}
		} else if vt.Kind == types.KindStruct && len(elemTypes) != len(s.Names) {
			c.diagAt(s, "destructuring arity mismatch: struct %s has %d fields, got %d", vt.Name, len(elemTypes), len(s.Names))
		}
		for i, name := range s.Names {
			et := types.Unknown
			if i < len(elemTypes) && elemTypes[i] != nil {
				et = elemTypes[i]
			} else if vt.Kind == types.KindVector || vt.Kind == types.KindArray || vt.Kind == types.KindSet {
				if vt.Elem != nil {
					et = vt.Elem
				}
			}
			var vi *VarInfo
			if s.Assign {
				vi = c.lookupAssignVar(name)
				if vi == nil {
					c.diagAt(s, "assignment to undeclared variable %q", name)
					vi = &VarInfo{Name: name, Type: et}
				} else {
					c.checkAssignableTarget(vi, s)
				}
			} else {
				vi = c.declareLocal(name, et, nil, s.Const)
			}
			vars = append(vars, vi)
		}
	}
	c.Info.Destructs[s] = vars
}

// lookupAssignVar resolves a destructuring assignment target in locals first
// and then module globals (needed for persistent REPL declarations).
func (c *Checker) lookupAssignVar(name string) *VarInfo {
	if v := c.lookupLocal(name); v != nil {
		return v
	}
	if c.mod != nil {
		if v, ok := c.mod.Globals[name]; ok {
			return v
		}
	}
	return nil
}

func (c *Checker) tupleElems(t *types.Type) []*types.Type {
	if t == nil {
		return nil
	}
	switch t.Kind {
	case types.KindTuple:
		return t.TupleElems
	case types.KindStruct, types.KindClass, types.KindInterface:
		if td := c.typeDefOf(t); td != nil {
			var out []*types.Type
			for _, f := range td.AllFields {
				if !f.Static {
					out = append(out, f.Type)
				}
			}
			return out
		}
	case types.KindVector, types.KindArray, types.KindSet:
		return []*types.Type{t.Elem}
	case types.KindMap:
		return []*types.Type{t.Key, t.Val}
	}
	return nil
}

func (c *Checker) checkAssignableTarget(vi *VarInfo, node ast.Node) bool {
	if vi.Const {
		c.diagAt(node, "cannot assign to constant %q", vi.Name)
		return false
	}
	return true
}

// ---------------------------------------------------------------------------
// Function body checking
// ---------------------------------------------------------------------------

func (c *Checker) checkFuncBody(fn *FuncInfo) {
	if fn == nil || fn.Decl == nil || fn.IsExtern {
		return
	}
	if c.checked[fn] {
		return
	}
	c.checked[fn] = true
	if fn.Decl.Body == nil {
		return
	}
	if len(fn.Decl.TypeParams) > 0 {
		// Generic function bodies are checked at instantiation; do a light check
		// with type params bound to unknown so obvious errors still surface.
		if c.typeParams == nil {
			c.typeParams = map[string]*types.Type{}
			for _, tp := range fn.Decl.TypeParams {
				c.typeParams[tp.Name] = &types.Type{Kind: types.KindUnknown, Name: "#" + tp.Name}
			}
			c.checkFuncBodyInner(fn)
			delete(c.typeParams, "__placeholder")
			for _, tp := range fn.Decl.TypeParams {
				delete(c.typeParams, tp.Name)
			}
			c.typeParams = nil
		}
		return
	}
	c.checkFuncBodyInner(fn)
}

func (c *Checker) checkFuncBodyInner(fn *FuncInfo) {
	savedFunc := c.curFunc
	savedAsync := c.asyncOK
	savedDefer := c.deferCount
	savedLoop := c.loop
	savedSwitch := c.switchL
	savedCatch := c.inCatch
	savedThis := c.thisVar
	savedType := c.curType
	savedInit := c.inInit
	savedTP := c.typeParams
	c.curFunc = fn
	// Inside a generic class body, type parameters resolve as placeholders so
	// methods can be type-checked without being flagged as unknown types.
	if fn.Receiver != nil && len(fn.Receiver.TypeParams) > 0 {
		if c.typeParams == nil {
			c.typeParams = map[string]*types.Type{}
		}
		for _, tp := range fn.Receiver.TypeParams {
			if _, exists := c.typeParams[tp.Name]; !exists {
				c.typeParams[tp.Name] = &types.Type{Kind: types.KindUnknown, Name: "#" + tp.Name}
			}
		}
	}
	c.asyncOK = fn.IsAsync || (fn.Receiver == nil && fn.Name == "main")
	c.deferCount = 0
	c.loop = 0
	c.switchL = 0
	c.inCatch = false
	c.inInit = false
	if fn.Receiver != nil {
		c.curType = fn.Receiver
	} else {
		c.curType = nil
	}
	c.pushBlock(true)
	// `this` inside instance methods.
	if fn.Receiver != nil && !fn.IsStatic {
		vi := c.declareLocal("this", fn.Receiver.Sem, nil, false)
		if vi != nil {
			vi.IsThis = true
		}
		c.thisVar = vi
	}
	// Parameters.
	for _, p := range fn.Params {
		vi := &VarInfo{Name: p.Name, Type: p.Type, Param: true}
		if c.curBlock != nil {
			if _, exists := c.curBlock.Vars[p.Name]; exists {
				c.diagAt(fn.Decl, "duplicate parameter %q", p.Name)
			}
			c.curBlock.Vars[p.Name] = vi
		}
		c.Info.ParamVars[&fn.Decl.Params[0]] = vi // placeholder; real param mapping below
	}
	// Map AST Params to VarInfo precisely.
	for i := range fn.Decl.Params {
		if i < len(fn.Params) {
			name := fn.Decl.Params[i].Name
			if v := c.curBlock.Vars[name]; v != nil {
				c.Info.ParamVars[&fn.Decl.Params[i]] = v
			} else {
				vi := &VarInfo{Name: name, Type: fn.Params[i].Type, Param: true}
				c.curBlock.Vars[name] = vi
				c.Info.ParamVars[&fn.Decl.Params[i]] = vi
			}
		}
	}
	// Constructor initializer list.
	if fn.IsCtor {
		c.checkCtorInitList(fn)
	}
	// Body statements (without a fresh block so params stay visible).
	for _, st := range fn.Decl.Body.Stmts {
		c.checkStmt(st)
	}
	c.popBlock()
	c.curFunc = savedFunc
	c.asyncOK = savedAsync
	c.deferCount = savedDefer
	c.loop = savedLoop
	c.switchL = savedSwitch
	c.inCatch = savedCatch
	c.thisVar = savedThis
	c.curType = savedType
	c.inInit = savedInit
	c.typeParams = savedTP
}

func (c *Checker) checkCtorInitList(fn *FuncInfo) {
	if fn == nil || fn.Decl == nil || len(fn.Decl.InitList) == 0 || fn.Receiver == nil {
		return
	}
	var out []CtorInit
	for _, it := range fn.Decl.InitList {
		ci := CtorInit{Name: it.Name, Args: it.Args}
		for _, a := range it.Args {
			c.checkExpr(a, false)
		}
		// Base class constructor?
		if fn.Receiver.Base != nil && it.Name == fn.Receiver.Base.Name {
			var argT []*types.Type
			for _, a := range it.Args {
				argT = append(argT, c.Info.Types[a])
			}
			ci.Base = c.pickCtor(fn.Receiver.Base, argT)
			out = append(out, ci)
			continue
		}
		if fi := findField(fn.Receiver, it.Name); fi != nil {
			ci.Field = fi
			if len(it.Args) == 1 && fi.Type != nil && fi.Type.Kind != types.KindUnknown {
				c.assignCheck(it.Args[0], fi.Type, "field "+it.Name)
			}
			out = append(out, ci)
			continue
		}
		c.diagAt(fn.Decl, "initializer %q does not name a field or base class of %s", it.Name, fn.Receiver.Name)
	}
	c.Info.CtorInits[fn.Decl] = out
}
