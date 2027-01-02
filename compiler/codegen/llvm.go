// Package codegen lowers a checked xmcpp module set to textual LLVM IR.
//
// The emitter targets modern textual LLVM IR with opaque pointers (ptr).
// Every reference type is a pointer to a heap object that starts with an
// XmHeader { i64 rc, ptr ti } and is managed by the ARC runtime in
// compiler/runtime/runtime.c.
package codegen

import (
	"fmt"
	"math"
	"runtime"
	"strconv"
	"strings"

	"github.com/xmcpp/xmcpp/compiler/ast"
	"github.com/xmcpp/xmcpp/compiler/checker"
	"github.com/xmcpp/xmcpp/compiler/diag"
	"github.com/xmcpp/xmcpp/compiler/types"
	"github.com/zdhsoft/xmutilsgo/xm"
)

// ---------------------------------------------------------------------------
// Generator state
// ---------------------------------------------------------------------------

type gen struct {
	info  *checker.Info
	mods  []*checker.ModuleInfo
	entry *checker.ModuleInfo
	diag  *diag.List

	funcs   map[*checker.FuncInfo]string
	fnNames map[string]int
	bodies  []string

	stringDefs []string
	stringMap  map[string]string
	strCount   int

	extraGlobals []string
	globalDefs   []string
	globalLoc    map[*checker.VarInfo]string
	globalSet    map[string]bool
	thunks       map[string]bool

	fDecls   []string
	fDeclSet map[string]bool
	argTypes map[*checker.FuncInfo][]string

	lambdaFn  map[*ast.LambdaExpr]string
	lambdaSeq int

	// current function context
	curFn *fnCtx

	// Optional-chain receiver override: while lowering the non-null branch of
	// a `?.` call, the receiver has already been evaluated (and possibly
	// unwrapped from optional<T>), so emitMethodCall/emitBuiltinMethod reuse it
	// instead of re-evaluating RecvExpr.
	chainSet   bool
	chainRecv  string
	chainRecvT *types.Type

	// Generic monomorphization state.
	specs     map[string]*checker.FuncInfo // key "origPtr:typeKey" -> specialized FuncInfo clone
	specOrder []*checker.FuncInfo          // deterministic emission order
	emitted   map[*checker.FuncInfo]bool   // bodies already emitted
	typeSpecs map[string]*checker.TypeDef  // "origTD.TypeID:typeKey" -> specialized TypeDef clone

	// curSubst maps generic type parameter names (without '#') to concrete
	// types while emitting a monomorphized function body.
	curSubst map[string]*types.Type
	curFunc  *checker.FuncInfo
}

// Emit generates textual LLVM IR for the checked program.
func Emit(info *checker.Info, list *diag.List) string {
	g := &gen{
		info:      info,
		mods:      info.Modules,
		entry:     info.Entry,
		diag:      list,
		funcs:     map[*checker.FuncInfo]string{},
		fnNames:   map[string]int{},
		stringMap: map[string]string{},
		globalLoc: map[*checker.VarInfo]string{},
		globalSet: map[string]bool{},
		thunks:    map[string]bool{},
		fDeclSet:  map[string]bool{},
		argTypes:  map[*checker.FuncInfo][]string{},
		lambdaFn:  map[*ast.LambdaExpr]string{},
		specs:     map[string]*checker.FuncInfo{},
		typeSpecs: map[string]*checker.TypeDef{},
		emitted:   map[*checker.FuncInfo]bool{},
	}
	g.run()
	return g.finish()
}

func (g *gen) errf(node ast.Node, format string, args ...any) {
	if g.diag == nil {
		return
	}
	file, line, col := "", 0, 0
	if node != nil {
		p := node.Span().Start
		file, line, col = p.File, p.Line, p.Col
	}
	g.diag.Errorf(file, line, col, format, args...)
}

func (g *gen) run() {
	g.collectTypeSpecs()
	g.emitStructDecls()
	g.emitSpecializedStructDecls()
	g.collectFunctions()
	g.emitRuntimeDecls()
	g.emitTypeDescriptors()
	g.emitSpecializedTypeDescriptors()
	g.emitGlobals()
	g.emitGlobalInit()
	g.emitFDecls()
	g.emitFunctionBodies()
	g.emitMain()
	g.emitLambdas()
	g.emitReflectThunks()
	g.emitTypeRegistrar()
}

// ---------------------------------------------------------------------------
// Type mapping
// ---------------------------------------------------------------------------

func (g *gen) llType(t *types.Type) string {
	if t == nil {
		return "ptr"
	}
	switch t.Kind {
	case types.KindVoid:
		return "void"
	case types.KindBool:
		return "i1"
	case types.KindByte:
		return "i8"
	case types.KindInt, types.KindUint, types.KindChar, types.KindEnum:
		switch t.IntBits() {
		case 8:
			return "i8"
		case 16:
			return "i16"
		case 32:
			return "i32"
		case 64:
			return "i64"
		case 128:
			return "i128"
		}
		return "i32"
	case types.KindF64:
		return "double"
	case types.KindString, types.KindDecimal, types.KindPointer, types.KindVector,
		types.KindArray, types.KindMap, types.KindSet, types.KindOptional,
		types.KindUnknown, types.KindStruct, types.KindClass, types.KindInterface,
		types.KindFunc, types.KindBuffer, types.KindChan, types.KindTuple, types.KindRange, types.KindType:
		return "ptr"
	}
	return "ptr"
}

func isRefType(t *types.Type) bool {
	if t == nil {
		return false
	}
	switch t.Kind {
	case types.KindString, types.KindDecimal, types.KindVector,
		types.KindArray, types.KindMap, types.KindSet, types.KindOptional,
		types.KindUnknown, types.KindStruct, types.KindClass, types.KindInterface,
		types.KindFunc, types.KindBuffer, types.KindChan, types.KindTuple, types.KindRange, types.KindType:
		return true
	}
	return false
}

func isSignedInt(t *types.Type) bool {
	if t == nil {
		return true
	}
	switch t.Kind {
	case types.KindInt, types.KindEnum:
		return true
	}
	return false
}

func isIntLike(t *types.Type) bool {
	if t == nil {
		return false
	}
	switch t.Kind {
	case types.KindBool, types.KindByte, types.KindInt, types.KindUint, types.KindChar, types.KindEnum:
		return true
	}
	return false
}

func isNumeric(t *types.Type) bool {
	if t == nil {
		return false
	}
	switch t.Kind {
	case types.KindInt, types.KindUint, types.KindF64, types.KindByte, types.KindChar, types.KindDecimal, types.KindEnum:
		return true
	}
	return false
}

func zeroLL(lt string) string {
	switch lt {
	case "double":
		return "0.0"
	case "i1":
		return "false"
	case "i8", "i16", "i32", "i64", "i128":
		return "0"
	}
	return "null"
}

// ---------------------------------------------------------------------------
// Struct declarations and runtime declarations
// ---------------------------------------------------------------------------

func (g *gen) emitStructDecls() {
	var b strings.Builder
	b.WriteString("%struct.XmHeader = type { i64, ptr }\n")
	b.WriteString("%struct.XmTypeInfo = type { ptr, i64, i64, i64, ptr, i64, ptr, ptr, i64 }\n")
	b.WriteString("%struct.XmMethodEntry = type { i64, ptr }\n")
	b.WriteString("%struct.XmString = type { %struct.XmHeader, i64, i64, ptr, ptr, ptr, i8, [7 x i8], ptr, ptr, i32 }\n")
	b.WriteString("%struct.XmClosure = type { %struct.XmHeader, ptr, ptr, ptr }\n")
	b.WriteString("\n")
	for _, td := range g.info.Classes {
		if td.Kind == "interface" || td.Kind == "enum" || td.Class == nil || len(td.TypeParams) > 0 {
			continue
		}
		fields := []string{"i64", "ptr"}
		for _, f := range td.AllFields {
			fields = append(fields, g.llFieldType(f.Type))
		}
		b.WriteString(xm.StringCat("%struct.", g.sanitize(td.Name), "_", xm.I(td.TypeID), " = type { ", strings.Join(fields, ", "), " }\n"))
	}
	g.extraGlobals = append(g.extraGlobals, b.String())
}

func (g *gen) llFieldType(t *types.Type) string {
	if t == nil || isRefType(t) {
		return "ptr"
	}
	lt := g.llType(t)
	if lt == "void" {
		return "ptr"
	}
	return lt
}

func (g *gen) emitRuntimeDecls() {
	decls := []string{
		"declare ptr @xm_alloc(i64, ptr)",
		"declare void @xm_fatal(ptr)",
		"declare void @xm_retain(ptr)",
		"declare void @xm_release(ptr)",
		"declare ptr @xm_str_new(ptr, i64)",
		"declare ptr @xm_str_concat(ptr, ptr)",
		"declare i64 @xm_str_eq(ptr, ptr)",
		"declare i64 @xm_str_cmp(ptr, ptr)",
		"declare i64 @xm_str_len(ptr)",
		"declare i64 @xm_str_byte_len(ptr)",
		"declare i64 @xm_str_char_at(ptr, i64)",
		"declare ptr @xm_str_substring(ptr, i64, i64)",
		"declare i64 @xm_str_contains(ptr, ptr)",
		"declare i64 @xm_str_starts_with(ptr, ptr)",
		"declare i64 @xm_str_ends_with(ptr, ptr)",
		"declare i64 @xm_str_index_of(ptr, ptr)",
		"declare ptr @xm_str_split(ptr, ptr)",
		"declare ptr @xm_str_trim(ptr)",
		"declare ptr @xm_str_to_lower(ptr)",
		"declare ptr @xm_str_to_upper(ptr)",
		"declare ptr @xm_str_replace(ptr, ptr, ptr)",
		"declare ptr @xm_str_from_i64(i64)",
		"declare ptr @xm_str_from_u64(i64)",
		"declare ptr @xm_str_from_f64(double)",
		"declare ptr @xm_str_from_bool(i64)",
		"declare ptr @xm_str_from_char(i64)",
		"declare i64 @xm_str_to_i64(ptr)",
		"declare i64 @xm_str_to_u64(ptr)",
		"declare double @xm_str_to_f64(ptr)",
		"declare ptr @xm_vec_new(i64, i64)",
		"declare void @xm_vec_set_tid(ptr, i64)",
		"declare void @xm_array_set_tid(ptr, i64)",
		"declare void @xm_vec_push(ptr, ptr)",
		"declare ptr @xm_vec_get(ptr, i64)",
		"declare void @xm_vec_set(ptr, i64, ptr)",
		"declare i64 @xm_vec_size(ptr)",
		"declare void @xm_vec_clear(ptr)",
		"declare void @xm_vec_resize(ptr, i64)",
		"declare ptr @xm_vec_clone(ptr)",
		"declare i64 @xm_vec_contains(ptr, ptr, i64)",
		"declare void @xm_vec_pop_to(ptr, ptr)",
		"declare i64 @xm_vec_pop_i64(ptr)",
		"declare double @xm_vec_pop_f64(ptr)",
		"declare ptr @xm_vec_pop_ref(ptr)",
		"declare i64 @xm_vec_pop_bool(ptr)",
		"declare ptr @xm_array_new(i64, i64, i64)",
		"declare ptr @xm_array_get(ptr, i64)",
		"declare void @xm_array_set(ptr, i64, ptr)",
		"declare i64 @xm_array_len(ptr)",
		"declare ptr @xm_map_new(i64, i64, i64, i64, i64)",
		"declare ptr @xm_map_get(ptr, ptr)",
		"declare ptr @xm_map_get_ptr(ptr, ptr)",
		"declare void @xm_map_insert(ptr, ptr, ptr)",
		"declare void @xm_map_remove(ptr, ptr)",
		"declare i64 @xm_map_contains(ptr, ptr)",
		"declare i64 @xm_map_size(ptr)",
		"declare void @xm_map_clear(ptr)",
		"declare ptr @xm_map_key_at(ptr, i64)",
		"declare ptr @xm_map_val_at(ptr, i64)",
		"declare ptr @xm_map_clone(ptr)",
		"declare ptr @xm_map_get_opt_ref(ptr, ptr)",
		"declare ptr @xm_map_get_opt_i64(ptr, ptr)",
		"declare ptr @xm_map_get_opt_f64(ptr, ptr)",
		"declare ptr @xm_set_new(i64, i64, i64)",
		"declare void @xm_set_insert(ptr, ptr)",
		"declare i64 @xm_set_contains(ptr, ptr)",
		"declare void @xm_set_remove(ptr, ptr)",
		"declare i64 @xm_set_size(ptr)",
		"declare void @xm_set_clear(ptr)",
		"declare ptr @xm_set_at(ptr, i64)",
		"declare ptr @xm_set_clone(ptr)",
		"declare ptr @xm_opt_new(i64, i64, ptr)",
		"declare i64 @xm_opt_has(ptr)",
		"declare ptr @xm_opt_data(ptr)",
		"declare ptr @xm_opt_wrap_i64(i64)",
		"declare ptr @xm_opt_wrap_ref(ptr)",
		"declare ptr @xm_opt_wrap_f64(double)",
		"declare i64 @xm_opt_unwrap_i64(ptr)",
		"declare ptr @xm_opt_unwrap_ref(ptr)",
		"declare double @xm_opt_unwrap_f64(ptr)",
		"declare ptr @xm_opt_get_or(ptr, ptr)",
		"declare i64 @xm_opt_get_or_i64(ptr, i64)",
		"declare double @xm_opt_get_or_f64(ptr, double)",
		"declare ptr @xm_box_i64(i64, i64)",
		"declare ptr @xm_box_f64(i64, double)",
		"declare ptr @xm_box_ref(i64, ptr)",
		"declare ptr @xm_box_bool_i64(i64)",
		"declare ptr @xm_box_char_i64(i64)",
		"declare ptr @xm_box_i8(i64)",
		"declare ptr @xm_box_i16(i64)",
		"declare ptr @xm_box_i32(i64)",
		"declare ptr @xm_box_i64_v(i64)",
		"declare ptr @xm_box_u8(i64)",
		"declare ptr @xm_box_u16(i64)",
		"declare ptr @xm_box_u32(i64)",
		"declare ptr @xm_box_u64(i64)",
		"declare ptr @xm_box_byte(i64)",
		"declare ptr @xm_box_f64_v(double)",
		"declare ptr @xm_box_string(ptr)",
		"declare ptr @xm_box_decimal(ptr)",
		"declare ptr @xm_box_obj(ptr)",
		"declare ptr @xm_box_ptr(ptr)",
		"declare ptr @xm_box_to_string(ptr)",
		"declare ptr @xm_box_to_string_public(ptr)",
		"declare i64 @xm_box_type_id(ptr)",
		"declare i64 @xm_box_is(ptr, i64)",
		"declare ptr @xm_box_as_i64(ptr, i64)",
		"declare ptr @xm_box_as_f64(ptr, i64)",
		"declare ptr @xm_box_as_ref(ptr, i64)",
		"declare i64 @xm_box_get_i64(ptr, i64)",
		"declare double @xm_box_get_f64(ptr, i64)",
		"declare ptr @xm_box_get_ref(ptr, i64)",
		"declare ptr @xm_box_get_obj(ptr, i64)",
		"declare i64 @xm_box_to_bool(ptr)",
		"declare void @xm_print_str(ptr, i64)",
		"declare void @xm_print_i64(i64, i64)",
		"declare void @xm_print_ptr(ptr, i64)",
		"declare void @xm_print_f64(double, i64)",
		"declare void @xm_print_bool(i64, i64)",
		"declare void @xm_print_char(i64, i64)",
		"declare void @xm_print_u64(i64, i64)",
		"declare void @xm_print_dec(ptr, i64)",
		"declare void @xm_print_obj(ptr, i64)",
		"declare void @xm_box_to_string_print(ptr, i64)",
		"declare void @xm_print_nl(i64)",
		"declare void @xm_flush(i64)",
		"declare ptr @xm_obj_to_string(ptr)",
		"declare ptr @xm_error_new(i64, ptr)",
		"declare ptr @xm_ioerror_new(i64, ptr)",
		"declare void @xm_try_enter(ptr)",
		"declare void @xm_try_leave()",
		"declare void @xm_throw(ptr)",
		"declare ptr @xm_exc_current()",
		"declare i64 @xm_exc_is_error(ptr)",
		"declare ptr @xm_closure_new(ptr, ptr, ptr)",
		"declare ptr @xm_closure_fn(ptr)",
		"declare ptr @xm_closure_env(ptr)",
		"declare ptr @xm_env_alloc(i64)",
		"declare i64 @xm_type_is(ptr, i64)",
		"declare i64 @xm_obj_type_id(ptr)",
		"declare ptr @xm_lookup_method(ptr, i64)",
		"declare void @xm_method_missing()",
		"declare void @xm_init_runtime_v2(i64, ptr)",
		"declare void @xm_register_type(ptr)",
		"@xm_ti_string = external global %struct.XmTypeInfo",
		"declare void @xm_register_enum_info(i64, ptr, ptr, i64)",
		"declare ptr @xm_enum_name(i64, i64)",
		"declare ptr @xm_enum_to_string(i64, i64)",
		"declare i64 @xm_enum_count(i64)",
		"declare ptr @xm_dec_from_i64(i64)",
		"declare ptr @xm_dec_from_str(ptr)",
		"declare ptr @xm_dec_from_f64(double)",
		"declare ptr @xm_dec_add(ptr, ptr)",
		"declare ptr @xm_dec_sub(ptr, ptr)",
		"declare ptr @xm_dec_mul(ptr, ptr)",
		"declare ptr @xm_dec_div(ptr, ptr)",
		"declare ptr @xm_dec_mod(ptr, ptr)",
		"declare i64 @xm_dec_cmp(ptr, ptr)",
		"declare i64 @xm_dec_eq(ptr, ptr)",
		"declare ptr @xm_dec_neg(ptr)",
		"declare ptr @xm_dec_to_str(ptr)",
		"declare double @xm_fmod(double, double)",
		"declare ptr @xm_str_index_str(ptr, i64)",
		"declare ptr @xm_str_char_at_str(ptr, i64)",
		"declare ptr @xm_str_at(ptr, i64)",
		"declare i64 @xm_str_char_code_at(ptr, i64)",
		"declare i64 @xm_str_code_point_at(ptr, i64)",
		"declare i64 @xm_str_includes(ptr, ptr, i64)",
		"declare i64 @xm_str_starts_with_at(ptr, ptr, i64)",
		"declare i64 @xm_str_ends_with_at(ptr, ptr, i64)",
		"declare i64 @xm_str_index_of_from(ptr, ptr, i64)",
		"declare i64 @xm_str_last_index_of(ptr, ptr, i64)",
		"declare i64 @xm_str_locale_compare(ptr, ptr)",
		"declare ptr @xm_str_normalize(ptr, ptr)",
		"declare ptr @xm_str_pad_start(ptr, i64, ptr)",
		"declare ptr @xm_str_pad_end(ptr, i64, ptr)",
		"declare ptr @xm_str_repeat(ptr, i64)",
		"declare ptr @xm_str_replace_all(ptr, ptr, ptr)",
		"declare ptr @xm_str_slice(ptr, i64, i64, i64)",
		"declare ptr @xm_str_split_limit(ptr, ptr, i64)",
		"declare ptr @xm_str_to_lower_case(ptr)",
		"declare ptr @xm_str_to_upper_case(ptr)",
		"declare ptr @xm_str_trim_start(ptr)",
		"declare ptr @xm_str_trim_end(ptr)",
		"declare ptr @xm_str_to_well_formed(ptr)",
		"declare i64 @xm_str_is_well_formed(ptr)",
		"declare ptr @xm_str_from_char_code(ptr)",
		"declare ptr @xm_str_from_code_points(ptr)",
		"declare ptr @xm_str_raw(ptr, ptr)",
		"declare i64 @xm_str_cp_count(ptr)",
		"declare ptr @xm_str_cp_at(ptr, i64)",
		"declare ptr @xm_buf_alloc(i64)",
		"declare ptr @xm_buf_alloc_unsafe(i64, i64)",
		"declare ptr @xm_buf_alloc_unsafe_slow(i64, i64)",
		"declare ptr @xm_buf_alloc_fill_byte(i64, i64)",
		"declare ptr @xm_buf_from_string(ptr, ptr)",
		"declare ptr @xm_buf_from_vec_i32(ptr)",
		"declare ptr @xm_buf_from_buf(ptr)",
		"declare ptr @xm_buf_concat(ptr, i64)",
		"declare i64 @xm_buf_len(ptr)",
		"declare i64 @xm_buf_byte_offset(ptr)",
		"declare i64 @xm_buf_get(ptr, i64)",
		"declare void @xm_buf_set_byte(ptr, i64, i64)",
		"declare i64 @xm_buf_at(ptr, i64)",
		"declare i64 @xm_buf_compare(ptr, ptr)",
		"declare i64 @xm_buf_equals(ptr, ptr)",
		"declare i64 @xm_buf_copy(ptr, ptr, i64, i64, i64)",
		"declare void @xm_buf_fill_byte(ptr, i64, i64, i64)",
		"declare ptr @xm_buf_fill_str(ptr, ptr, i64, i64, ptr)",
		"declare i64 @xm_buf_index_of_byte(ptr, i64, i64, i64, i32)",
		"declare i64 @xm_buf_index_of_str(ptr, ptr, i64, i64, ptr, i32)",
		"declare i64 @xm_buf_index_of_buf(ptr, ptr, i64, i64, i32)",
		"declare ptr @xm_buf_subarray(ptr, i64, i64)",
		"declare ptr @xm_buf_reverse(ptr)",
		"declare ptr @xm_buf_swap16(ptr)",
		"declare ptr @xm_buf_swap32(ptr)",
		"declare ptr @xm_buf_swap64(ptr)",
		"declare ptr @xm_buf_to_string(ptr, ptr, i64, i64)",
		"declare ptr @xm_buf_slice_enc(ptr, ptr, i64, i64)",
		"declare i64 @xm_buf_write(ptr, ptr, i64, i64, ptr)",
		"declare i64 @xm_buf_byte_length_str(ptr, ptr)",
		"declare ptr @xm_buf_to_json(ptr)",
		"declare void @xm_print_buf(ptr, i64)",
		"declare i64 @xm_buf_read_uint(ptr, i64, i64, i32)",
		"declare i64 @xm_buf_read_int(ptr, i64, i64, i32)",
		"declare i64 @xm_buf_write_uint(ptr, i64, i64, i64, i32)",
		"declare double @xm_buf_read_f32(ptr, i64, i32)",
		"declare double @xm_buf_read_f64(ptr, i64, i32)",
		"declare i64 @xm_buf_write_f32(ptr, double, i64, i32)",
		"declare i64 @xm_buf_write_f64(ptr, double, i64, i32)",
		"declare i64 @xm_buf_is_encoding(ptr)",
		"declare i64 @xm_buf_is_ascii(ptr)",
		"declare i64 @xm_buf_is_utf8(ptr)",
		"declare i64 @xm_buf_is_latin1_str(ptr)",
		"declare i64 @xm_buf_is_buffer(ptr)",
		"declare ptr @xm_buf_atob(ptr)",
		"declare ptr @xm_buf_btoa(ptr)",
		"declare ptr @xm_buf_transcode(ptr, ptr, ptr)",
		"declare ptr @xm_buf_copy_bytes_from(ptr, i64, i64)",
		"declare void @xm_buf_set_buf(ptr, ptr, i64)",
		"declare void @xm_buf_set_vec(ptr, ptr, i64)",
		"declare i64 @xm_buf_string_length(ptr, ptr)",
		"declare i64 @xm_buf_pool_size_get()",
		"declare i64 @xm_buf_max_length_get()",
		"declare i64 @xm_buf_inspect_max_get()",
		"declare ptr @xm_chan_make(i64, i64, i64)",
		"declare void @xm_chan_send(ptr, ptr)",
		"declare i64 @xm_chan_recv(ptr, ptr)",
		"declare void @xm_chan_close(ptr)",
		"declare i64 @xm_chan_len(ptr)",
		"declare i64 @xm_chan_cap(ptr)",
		"declare i64 @xm_chan_select(i64, ptr, ptr, ptr, ptr, i64)",
		"declare void @xm_chan_select_park()",
		"declare void @xm_go_spawn(ptr, ptr)",
		"declare void @xm_sched_drain()",
		"declare ptr @xm_reflect_type(i64, ptr)",
		"declare ptr @xm_reflect_value(ptr, ptr)",
		"declare ptr @xm_reflect_name(ptr)",
		"declare ptr @xm_reflect_kind(ptr)",
		"declare i64 @xm_reflect_is_struct(ptr)",
		"declare i64 @xm_reflect_is_class(ptr)",
		"declare i64 @xm_reflect_is_enum(ptr)",
		"declare i64 @xm_reflect_field_count(ptr)",
		"declare ptr @xm_reflect_fields(ptr)",
		"declare ptr @xm_reflect_field(ptr, ptr)",
		"declare ptr @xm_reflect_method(ptr, ptr)",
		"declare ptr @xm_reflect_create(ptr)",
		"declare void @xm_reflect_register_layout(i64, ptr, i64)",
		"declare ptr @xm_reflect_methods(ptr)",
		"declare ptr @xm_reflect_members(ptr)",
		"declare i64 @xm_reflect_has_decorator(ptr, ptr)",
		"declare ptr @xm_reflect_field_name(ptr)",
		"declare ptr @xm_reflect_field_type(ptr)",
		"declare ptr @xm_reflect_field_get(ptr)",
		"declare void @xm_reflect_field_set(ptr, ptr)",
		"declare ptr @xm_reflect_field_tag(ptr, ptr)",
		"declare ptr @xm_reflect_method_name(ptr)",
		"declare ptr @xm_reflect_member_name(ptr)",
		"declare ptr @xm_reflect_member_value(ptr)",
		"declare ptr @xm_reflect_call(ptr, ptr, ptr)",
		"declare void @xm_reflect_register_type(i64, ptr, i64)",
		"declare void @xm_reflect_register_field(i64, ptr, i64, i64, i64, i64)",
		"declare void @xm_reflect_register_field_tag(i64, ptr, ptr, ptr)",
		"declare void @xm_reflect_register_method(i64, ptr, i64, ptr)",
		"declare void @xm_reflect_register_decorator(i64, ptr)",
		"declare void @xm_reflect_register_member(i64, ptr, i64)",
		"declare void @xm_vec_push_ref(ptr, ptr)",
		"declare ptr @xm_vec_new(i64, i64)",
		"declare void @xm_vec_set_tid(ptr, i64)",
		"declare void @xm_array_set_tid(ptr, i64)",
		"declare ptr @xm_stdin_read_line()",
		"declare ptr @xm_stdin_read_line_opt()",
		"declare void @xm_console_clear()",
		"declare i64 @xm_str_len_i64(ptr)",
		"declare i64 @xm_str_byte_len_i64(ptr)",
		"declare i64 @xm_str_char_at_i64(ptr, i64)",
		"declare i64 @setjmp(ptr) returns_twice",
		"declare ptr @malloc(i64)",
		"declare void @free(ptr)",
	}
	seen := map[string]bool{}
	var b strings.Builder
	for _, d := range decls {
		if seen[d] {
			continue
		}
		seen[d] = true
		b.WriteString(d)
		b.WriteString("\n")
	}
	g.extraGlobals = append(g.extraGlobals, b.String())
}

// ---------------------------------------------------------------------------
// Function naming
// ---------------------------------------------------------------------------

func (g *gen) sanitize(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_':
			b.WriteRune(r)
		default:
			b.WriteRune('_')
		}
	}
	if b.Len() == 0 {
		return "x"
	}
	return b.String()
}

func (g *gen) modName(mod *checker.ModuleInfo) string {
	if mod == nil {
		return "m"
	}
	return g.sanitize(mod.Name)
}

// typeKey renders concrete type arguments into a deterministic key fragment.
func typeKey(args []*types.Type) string {
	parts := make([]string, 0, len(args))
	for _, a := range args {
		if a == nil {
			parts = append(parts, "unknown")
		} else {
			parts = append(parts, a.String())
		}
	}
	return strings.Join(parts, ",")
}

// specFunc returns (creating on first use) the concrete FuncInfo clone for a
// generic free function/method/ctor and the given type arguments. It also
// substitutes parameter/result types and assigns a unique mangled name.
func (g *gen) specializeGenericFunc(fn *checker.FuncInfo, typeArgs []*types.Type) *checker.FuncInfo {
	if fn == nil {
		return nil
	}
	origin := fn
	if fn.GenericOrigin != nil {
		origin = fn.GenericOrigin
	}
	if len(typeArgs) == 0 && fn.TypeArgs != nil {
		typeArgs = fn.TypeArgs
	}
	if origin == nil || origin.Decl == nil {
		return fn
	}
	tps := origin.Decl.TypeParams
	if len(tps) == 0 && origin.Receiver != nil {
		tps = origin.Receiver.TypeParams
	}
	if len(tps) == 0 {
		return fn
	}
	if g.specs == nil {
		g.specs = map[string]*checker.FuncInfo{}
		g.emitted = map[*checker.FuncInfo]bool{}
	}
	key := xm.StringCat(fmt.Sprintf("%p", origin), ":", typeKey(typeArgs))
	if sp, ok := g.specs[key]; ok {
		return sp
	}
	sp := *origin
	sp.TypeParams = nil
	sp.GenericOrigin = origin
	sp.TypeArgs = typeArgs
	sp.Mangled = ""
	// Substitute parameters/result.
	subst := map[string]*types.Type{}
	for i, tp := range tps {
		if i < len(typeArgs) {
			subst[tp.Name] = typeArgs[i]
		}
	}
	sp.Params = make([]checker.ParamInfo, len(origin.Params))
	for i, p := range origin.Params {
		sp.Params[i] = p
		sp.Params[i].Type = substTypeVar(p.Type, subst)
		sp.Params[i].ElemType = substTypeVar(p.ElemType, subst)
	}
	sp.Result = substTypeVar(origin.Result, subst)
	// Mangled name: source name + concrete type args.
	base := origin.Name
	if origin.Receiver != nil {
		base = origin.Receiver.Name + "_" + origin.Name
	}
	if origin.IsCtor {
		idx := 0
		if origin.Receiver != nil {
			for i, ct := range origin.Receiver.Ctors {
				if ct == origin {
					idx = i
					break
				}
			}
		}
		base = origin.Receiver.Name + "_ctor_" + xm.I(idx)
	}
	sp.Mangled = sanitizeIdent(xm.StringCat("xm_g_", base, "__", typeKey(typeArgs)))
	g.specs[key] = &sp
	g.specOrder = append(g.specOrder, &sp)
	return &sp
}

// substTypeVar substitutes #T placeholders inside a types.Type.
func substTypeVar(t *types.Type, subst map[string]*types.Type) *types.Type {
	if t == nil {
		return types.Unknown
	}
	if t.Kind == types.KindUnknown && strings.HasPrefix(t.Name, "#") {
		if r, ok := subst[strings.TrimPrefix(t.Name, "#")]; ok {
			return r
		}
		return types.Unknown
	}
	switch t.Kind {
	case types.KindPointer:
		return types.Pointer(substTypeVar(t.Elem, subst))
	case types.KindVector:
		return types.Vector(substTypeVar(t.Elem, subst))
	case types.KindArray:
		return types.Array(substTypeVar(t.Elem, subst), t.ArrayLen)
	case types.KindMap:
		return types.Map(substTypeVar(t.Key, subst), substTypeVar(t.Val, subst))
	case types.KindSet:
		return types.Set(substTypeVar(t.Elem, subst))
	case types.KindOptional:
		return types.Optional(substTypeVar(t.Elem, subst))
	case types.KindChan:
		return types.Chan(substTypeVar(t.Elem, subst), t.ChanDir)
	case types.KindBuffer:
		return types.Buffer
	case types.KindFunc:
		var ps []*types.Type
		for _, p := range t.ParamTypes {
			ps = append(ps, substTypeVar(p, subst))
		}
		return types.FuncType(ps, substTypeVar(t.Result, subst))
	}
	return t
}

func sanitizeIdent(s string) string {
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteRune('_')
		}
	}
	return b.String()
}

func (g *gen) funcName(fn *checker.FuncInfo) string {
	if fn == nil {
		return ""
	}
	if n, ok := g.funcs[fn]; ok {
		return n
	}
	// Monomorphized specializations get a stable mangled name derived from the
	// source function plus concrete type arguments.
	if fn.Mangled != "" && fn.Decl != nil {
		g.funcs[fn] = fn.Mangled
		return fn.Mangled
	}
	// A generic call carries a substituted copy (GenericOrigin + TypeArgs):
	// resolve it to the monomorphized specialization's mangled name.
	if fn.GenericOrigin != nil || len(fn.TypeArgs) > 0 || (fn.Decl != nil && len(fn.Decl.TypeParams) > 0) {
		origin := fn.GenericOrigin
		if origin == nil {
			origin = fn
		}
		sp := g.specializeGenericFunc(origin, g.substTypeArgs(fn.TypeArgs))
		if sp != nil && sp != fn {
			return g.funcName(sp)
		}
	}
	// Free functions without a body map directly to runtime symbols/forward
	// declarations. Receiver-bound members and operators must always be
	// mangled so Clang never sees non-identifier LLVM symbols like
	// `@operator+` or `@Class::method`.
	if fn.Decl == nil || (fn.Decl.Body == nil && fn.Receiver == nil && fn.Operator == "") || fn.Decl.Extern {
		name := fn.Name
		if fn.Decl != nil && fn.Decl.Name != "" {
			name = fn.Decl.Name
		}
		g.funcs[fn] = name
		return name
	}
	mod := g.modName(fn.Mod)
	base := ""
	switch {
	case fn.Receiver != nil && fn.IsCtor:
		idx := 0
		for i, c := range fn.Receiver.Ctors {
			if c == fn {
				idx = i
				break
			}
		}
		base = xm.StringCat("xm_ctor_", mod, "_", g.sanitize(fn.Receiver.Name), "_", xm.I(idx))
	case fn.Receiver != nil && fn.IsDtor:
		base = xm.StringCat("xm_dtor_", mod, "_", g.sanitize(fn.Receiver.Name))
	case fn.Receiver != nil && fn.Operator != "":
		base = xm.StringCat("xm_op_", mod, "_", g.sanitize(fn.Receiver.Name), "_", g.sanitize(fn.Operator))
	case fn.Receiver != nil:
		base = xm.StringCat("xm_m_", mod, "_", g.sanitize(fn.Receiver.Name), "_", g.sanitize(fn.Name))
	case fn.Operator != "":
		base = xm.StringCat("xm_fop_", mod, "_", g.sanitize(fn.Operator))
	default:
		base = xm.StringCat("xm_f_", mod, "_", g.sanitize(fn.Name))
	}
	n := base
	if cnt, ok := g.fnNames[base]; ok {
		g.fnNames[base] = cnt + 1
		n = xm.StringCat(base, "_", xm.I(cnt+1))
	} else {
		g.fnNames[base] = 0
	}
	g.funcs[fn] = n
	return n
}

func (g *gen) collectFunctions() {
	for _, fn := range g.info.AllFuncs {
		if fn == nil || fn.Decl == nil {
			continue
		}
		g.funcName(fn)
	}
	// Lambdas get deterministic lifted names.
	for _, m := range g.mods {
		if m.File == nil {
			continue
		}
		ast.Walk(m.File, func(n ast.Node) bool {
			if l, ok := n.(*ast.LambdaExpr); ok {
				g.lambdaSeq++
				g.lambdaFn[l] = xm.StringCat("xm_lambda_", xm.I(g.lambdaSeq))
			}
			return true
		})
	}
}

// ---------------------------------------------------------------------------
// Type descriptors and method tables
// ---------------------------------------------------------------------------

func (g *gen) typeInfoSym(td *checker.TypeDef) string {
	return g.typeInfoSymT(td, nil)
}

func (g *gen) typeInfoSymT(td *checker.TypeDef, t *types.Type) string {
	td = g.instantiatedTD(td, t)
	if td == nil {
		return "xm_ti_unknown"
	}
	return xm.StringCat("xm_ti_", g.sanitize(td.Name), "_", xm.I(td.TypeID))
}

func (g *gen) emitTypeDescriptors() {
	var b strings.Builder
	for _, td := range g.info.Classes {
		if len(td.TypeParams) > 0 {
			continue
		}
		if td.Kind == "interface" {
			// interfaces still need a descriptor so type_is can match them
		}
		tid := td.TypeID
		if tid <= 0 {
			tid = 100
		}
		name := td.Name
		kind := int64(1)
		switch td.Kind {
		case "struct":
			kind = 2
		case "interface":
			kind = 3
		case "enum":
			kind = 4
		}
		parent := int64(-1)
		if td.Base != nil {
			parent = td.Base.TypeID
		}
		// Type name cstring
		tnameSym := xm.StringCat(".tname_", g.sanitize(td.Name), "_", xm.I(td.TypeID))
		bytes := llEscapeBytes(name) + "\\00"
		b.WriteString(xm.StringCat("@", tnameSym, " = private unnamed_addr constant [", xm.I(len(name)+1), " x i8] c\"", bytes, "\", align 1\n"))
		// Interfaces array
		ifaceSym := "null"
		ifac, ifacCount := g.ifaceArray(td)
		if ifacCount > 0 {
			ifaceSym = ifac
		}
		dtorSym := "null"
		if td.Dtor != nil {
			dtorSym = xm.StringCat("@", g.funcName(td.Dtor))
		}
		methodSym := "null"
		methods := g.methodEntries(td)
		mcount := len(methods)
		if mcount > 0 {
			methodSym = xm.StringCat("methods_", g.sanitize(td.Name), "_", xm.I(td.TypeID))
			b.WriteString(xm.StringCat("@", methodSym, " = internal constant [", xm.I(mcount), " x %struct.XmMethodEntry] [", strings.Join(methods, ", "), "]\n"))
			methodSym = xm.StringCat("@", methodSym)
		}
		tiSym := g.typeInfoSym(td)
		b.WriteString(xm.StringCat(
			"@", tiSym, " = internal global %struct.XmTypeInfo { ptr @", tnameSym,
			", i64 ", xm.I(tid),
			", i64 ", xm.I(kind),
			", i64 ", xm.I(parent),
			", ptr ", ifaceSym,
			", i64 ", xm.I(ifacCount),
			", ptr ", dtorSym,
			", ptr ", methodSym,
			", i64 ", xm.I(mcount),
			" }, align 8\n"))
	}
	g.extraGlobals = append(g.extraGlobals, b.String())
}

func (g *gen) ifaceArray(td *checker.TypeDef) (string, int) {
	if len(td.Interfaces) == 0 {
		return "null", 0
	}
	sym := xm.StringCat("ifaces_", g.sanitize(td.Name), "_", xm.I(td.TypeID))
	parts := make([]string, 0, len(td.Interfaces))
	for _, it := range td.Interfaces {
		parts = append(parts, xm.StringCat("i64 ", xm.I(it.TypeID)))
	}
	g.extraGlobals = append(g.extraGlobals, xm.StringCat("@", sym, " = internal constant [", xm.I(len(parts)), " x i64] [", strings.Join(parts, ", "), "]\n"))
	return xm.StringCat("@", sym), len(parts)
}

func (g *gen) methodEntries(td *checker.TypeDef) []string {
	var out []string
	seen := map[int64]bool{}
	for _, m := range td.AllMethods {
		if m == nil || m.Decl == nil || m.Decl.Body == nil || m.IsCtor || m.IsDtor || m.IsStatic || m.Operator != "" {
			continue
		}
		if len(m.Decl.TypeParams) > 0 || (m.Receiver != nil && len(m.Receiver.TypeParams) > 0) {
			continue
		}
		if seen[m.MethodID] {
			continue
		}
		seen[m.MethodID] = true
		out = append(out, xm.StringCat("%struct.XmMethodEntry { i64 ", xm.I(m.MethodID), ", ptr @", g.funcName(m), " }"))
	}
	return out
}

// ---------------------------------------------------------------------------
// Globals
// ---------------------------------------------------------------------------

func (g *gen) globalSym(v *checker.VarInfo) string {
	if s, ok := g.globalLoc[v]; ok {
		return s
	}
	base := xm.StringCat("g_", g.modName(v.Mod), "_", g.sanitize(v.Name))
	if v.Field != nil {
		base = xm.StringCat("g_", g.modName(v.Mod), "_s_", g.sanitize(v.Name))
	}
	s := base
	for i := 1; g.globalSet[s]; i++ {
		s = xm.StringCat(base, "_", xm.I(i))
	}
	g.globalLoc[v] = s
	g.globalSet[s] = true
	return s
}

func (g *gen) emitGlobals() {
	var defs []string
	add := func(v *checker.VarInfo) {
		if v == nil {
			return
		}
		t := v.Type
		if t == nil {
			t = types.Unknown
		}
		sym := g.globalSym(v)
		defs = append(defs, xm.StringCat("@", sym, " = internal global ", g.llType(t), " ", zeroLL(g.llType(t)), ", align 8\n"))
	}
	for _, m := range g.mods {
		for _, v := range m.GlobalOrd {
			add(v)
		}
	}
	for _, td := range g.info.Classes {
		for _, v := range td.StaticOrd {
			add(v)
		}
	}
	g.globalDefs = defs
}

func (g *gen) emitGlobalInit() {
	saved := g.curFn
	c := g.newFn("xm_init_globals", "", nil, types.Void)
	g.curFn = c
	for _, m := range g.mods {
		for _, v := range m.GlobalOrd {
			if v.Decl != nil && v.Decl.Init != nil {
				g.emitGlobalInitAssign(v)
			}
		}
	}
	for _, td := range g.info.Classes {
		for _, v := range td.StaticOrd {
			if v.Init != nil {
				g.emitGlobalInitAssign(v)
			}
		}
	}
	c.emit("  ret void")
	c.terminated = true
	g.curFn = saved
	g.bodies = append(g.bodies, c.build())
}

func (g *gen) emitGlobalInitAssign(v *checker.VarInfo) {
	init := v.Init
	if v.Decl != nil && v.Decl.Init != nil {
		init = v.Decl.Init
	}
	if init == nil {
		return
	}
	t := v.Type
	if t == nil {
		t = types.Unknown
	}
	val, vt := g.expr(init)
	val = g.convert(val, vt, t, init)
	sym := g.globalSym(v)
	lt := g.llType(t)
	if lt == "void" {
		lt = "ptr"
	}
	g.curFn.emit(xm.StringCat("  store ", lt, " ", val, ", ptr @", sym))
}

// ---------------------------------------------------------------------------
// Function declarations & main
// ---------------------------------------------------------------------------

func (g *gen) paramSignature(fn *checker.FuncInfo) (string, []*types.Type) {
	var decls []string
	var ts []*types.Type
	idx := 0
	if fn.Receiver != nil && !fn.IsStatic {
		decls = append(decls, xm.StringCat("ptr %arg", xm.I(idx)))
		ts = append(ts, fn.Receiver.Sem)
		idx++
	}
	for _, p := range fn.Params {
		lt := g.llType(p.Type)
		if p.Variadic {
			lt = "ptr"
		}
		if lt == "void" {
			lt = "ptr"
		}
		decls = append(decls, xm.StringCat(lt, " %arg", xm.I(idx)))
		ts = append(ts, p.Type)
		idx++
	}
	return strings.Join(decls, ", "), ts
}

func (g *gen) emitFDecls() {
	var b strings.Builder
	for _, fn := range g.info.AllFuncs {
		if fn == nil || fn.Decl == nil {
			continue
		}
		name := g.funcName(fn)
		if g.fDeclSet[name] {
			continue
		}
		g.fDeclSet[name] = true
		params, _ := g.paramSignature(fn)
		ret := g.llType(fn.Result)
		if fn.Result == nil {
			ret = "void"
		}
		if !(fn.Decl.Extern || fn.IsForward || fn.Decl.Body == nil) {
			continue
		}
		b.WriteString(xm.StringCat("declare ", ret, " @", name, "(", params, ")\n"))
	}
	g.fDecls = append(g.fDecls, b.String())
}

func (g *gen) emitMain() {
	saved := g.curFn
	c := g.newFn("main", "i32 %argc, ptr %argv", []*types.Type{types.I32, types.Pointer(types.Unknown)}, types.I32)
	g.curFn = c
	c.emit("  %argc_i = sext i32 %argc to i64")
	c.emit("  call void @xm_init_runtime_v2(i64 %argc_i, ptr %argv)")
	c.emit("  call void @xm_init_types()")
	c.emit("  call void @xm_init_globals()")
	var mainFn *checker.FuncInfo
	if g.entry != nil {
		for _, fn := range g.info.AllFuncs {
			if fn != nil && fn.Decl != nil && fn.Name == "main" && fn.Receiver == nil && fn.Mod == g.entry {
				mainFn = fn
				break
			}
		}
	}
	if mainFn == nil {
		for _, fn := range g.info.AllFuncs {
			if fn != nil && fn.Decl != nil && fn.Name == "main" && fn.Receiver == nil {
				mainFn = fn
				break
			}
		}
	}
	if mainFn != nil {
		name := g.funcName(mainFn)
		rt := mainFn.Result
		if rt == nil || rt.Kind == types.KindVoid {
			c.emit(xm.StringCat("  call void @", name, "()"))
			c.emit("  call void @xm_sched_drain()")
			c.emit("  ret i32 0")
		} else {
			c.emit(xm.StringCat("  %main_res = call ", g.llType(rt), " @", name, "()"))
			c.emit("  call void @xm_sched_drain()")
			if g.llType(rt) == "i32" {
				c.emit("  ret i32 %main_res")
			} else {
				c.emit("  ret i32 0")
			}
		}
	} else {
		c.emit("  ret i32 0")
	}
	c.terminated = true
	g.curFn = saved
	g.bodies = append(g.bodies, c.build())
}

func (g *gen) emitTypeRegistrar() {
	saved := g.curFn
	c := g.newFn("xm_init_types", "", nil, types.Void)
	g.curFn = c
	// Enum info first (needs name/value arrays), then class descriptors.
	var data strings.Builder
	for _, td := range g.info.Classes {
		if td.Kind == "enum" {
			n := len(td.Members)
			if n == 0 {
				continue
			}
			namesSym := xm.StringCat("enum_names_", g.sanitize(td.Name), "_", xm.I(td.TypeID))
			valsSym := xm.StringCat("enum_vals_", g.sanitize(td.Name), "_", xm.I(td.TypeID))
			var namePtrs []string
			var vals []string
			for _, mem := range td.Members {
				nsym := xm.StringCat(".ename_", g.sanitize(td.Name), "_", g.sanitize(mem.Name))
				bytes := llEscapeBytes(mem.Name) + "\\00"
				data.WriteString(xm.StringCat("@", nsym, " = private unnamed_addr constant [", xm.I(len(mem.Name)+1), " x i8] c\"", bytes, "\", align 1\n"))
				namePtrs = append(namePtrs, xm.StringCat("ptr @", nsym))
				vals = append(vals, xm.StringCat("i64 ", xm.I(mem.Value)))
			}
			data.WriteString(xm.StringCat("@", namesSym, " = internal constant [", xm.I(n), " x ptr] [", strings.Join(namePtrs, ", "), "]\n"))
			data.WriteString(xm.StringCat("@", valsSym, " = internal constant [", xm.I(n), " x i64] [", strings.Join(vals, ", "), "]\n"))
			c.emit(xm.StringCat("  call void @xm_register_enum_info(i64 ", xm.I(td.TypeID), ", ptr @", namesSym, ", ptr @", valsSym, ", i64 ", xm.I(n), ")"))
		}
	}
	for _, td := range g.info.Classes {
		if len(td.TypeParams) > 0 {
			continue
		}
		sym := g.typeInfoSym(td)
		c.emit(xm.StringCat("  call void @xm_register_type(ptr @", sym, ")"))
	}
	for _, td := range g.typeSpecs {
		if td == nil {
			continue
		}
		sym := xm.StringCat("xm_ti_", g.sanitize(td.Name), "_", xm.I(td.TypeID))
		c.emit(xm.StringCat("  call void @xm_register_type(ptr @", sym, ")"))
	}
	g.emitReflectRegistrar(c, &data)
	c.emit("  ret void")
	c.terminated = true
	g.curFn = saved
	g.extraGlobals = append(g.extraGlobals, data.String())
	g.bodies = append(g.bodies, c.build())
}

func (g *gen) emitLambdas() {
	for _, m := range g.mods {
		if m.File == nil {
			continue
		}
		ast.Walk(m.File, func(n ast.Node) bool {
			if l, ok := n.(*ast.LambdaExpr); ok {
				g.emitLambda(l)
			}
			return true
		})
	}
}

func (g *gen) emitLambda(l *ast.LambdaExpr) {
	li := g.info.Lambdas[l]
	name := g.lambdaFn[l]
	if name == "" {
		return
	}
	params := "ptr %arg0"
	var pts []*types.Type
	pts = append(pts, types.Pointer(types.Unknown))
	res := types.Void
	if li != nil {
		var parts []string
		parts = append(parts, "ptr %arg0")
		for i, p := range li.Params {
			lt := g.llType(p.Type)
			if lt == "void" {
				lt = "ptr"
			}
			parts = append(parts, xm.StringCat(lt, " %arg", xm.I(i+1)))
			pts = append(pts, p.Type)
		}
		params = strings.Join(parts, ", ")
		if li.Result != nil {
			res = li.Result
		}
	}
	saved := g.curFn
	c := g.newFn(name, params, pts, res)
	g.curFn = c
	// Load captured values from env.
	if li != nil {
		for i, cap := range li.Captures {
			capT := cap.Type
			if capT == nil {
				capT = types.Unknown
			}
			vi := &checker.VarInfo{Name: cap.Name, Type: capT}
			if cap.This {
				vi.IsThis = true
			}
			sl := g.declFromSlotNoEmit(c, vi)
			c.locals[vi] = sl
			c.names[cap.Name] = sl
			envBase := c.temp()
			c.emit(xm.StringCat("  ", envBase, " = load ptr, ptr %slot_arg0"))
			slotPtr := c.temp()
			c.emit(xm.StringCat("  ", slotPtr, " = getelementptr i8, ptr ", envBase, ", i64 ", xm.I(i*8)))
			if isRefType(capT) {
				v := c.temp()
				c.emit(xm.StringCat("  ", v, " = load ptr, ptr ", slotPtr))
				c.emit(xm.StringCat("  store ptr ", v, ", ptr ", sl.ptr))
				if cap.This {
					c.this = sl.ptr
				}
			} else {
				raw := c.temp()
				c.emit(xm.StringCat("  ", raw, " = load i64, ptr ", slotPtr))
				cv := g.convertInt64To(raw, capT)
				c.emit(xm.StringCat("  store ", g.llType(capT), " ", cv, ", ptr ", sl.ptr))
				if cap.This {
					c.this = sl.ptr
				}
			}
		}
		for i, p := range li.Params {
			vi := &checker.VarInfo{Name: p.Name, Type: p.Type}
			as := c.params[xm.StringCat("%arg", xm.I(i+1))]
			if as != nil {
				sl := &slot{name: p.Name, ptr: as.ptr, t: p.Type}
				c.locals[vi] = sl
				c.names[p.Name] = sl
			}
		}
	}
	if l.Body != nil {
		g.emitNonTargetBlock(l.Body)
	}
	if !c.terminated {
		c.emit(g.defaultRet())
		c.terminated = true
	}
	g.curFn = saved
	g.bodies = append(g.bodies, c.build())
}

func (g *gen) declFromSlotNoEmit(c *fnCtx, vi *checker.VarInfo) *slot {
	lt := g.llType(vi.Type)
	if lt == "void" {
		lt = "ptr"
	}
	ptr := c.temp()
	c.emit(xm.StringCat("  ", ptr, " = alloca ", lt))
	return &slot{name: vi.Name, ptr: ptr, t: vi.Type}
}

// ---------------------------------------------------------------------------
// String literals
// ---------------------------------------------------------------------------

func llEscapeBytes(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 0x20 && c < 0x7f && c != '"' && c != '\\' {
			b.WriteByte(c)
		} else {
			b.WriteString(fmt.Sprintf("\\%02X", c))
		}
	}
	return b.String()
}

func (g *gen) stringGlobal(s string) string {
	if sym, ok := g.stringMap[s]; ok {
		return sym
	}
	id := g.strCount
	g.strCount++
	dataSym := xm.StringCat(".str.", xm.I(id))
	metaSym := xm.StringCat(".xmstr.", xm.I(id))
	byteLen := len(s)
	unitLen := 0
	for _, r := range s {
		if r > 0xFFFF {
			unitLen += 2
		} else {
			unitLen++
		}
	}
	bytes := llEscapeBytes(s) + "\\00"
	g.stringDefs = append(g.stringDefs, xm.StringCat(
		"@", dataSym, " = private unnamed_addr constant [", xm.I(byteLen+1), " x i8] c\"", bytes, "\", align 1\n",
		"@", metaSym, " = global %struct.XmString { %struct.XmHeader { i64 -1, ptr @xm_ti_string }, i64 ",
		xm.I(unitLen), ", i64 ", xm.I(byteLen), ", ptr @", dataSym,
		", ptr null, ptr null, i8 0, [7 x i8] zeroinitializer, ptr null, ptr null, i32 0 }, align 8\n",
	))
	g.stringMap[s] = xm.StringCat("@", metaSym)
	return xm.StringCat("@", metaSym)
}

// ---------------------------------------------------------------------------
// Final output
// ---------------------------------------------------------------------------

func (g *gen) finish() string {
	var b strings.Builder
	b.WriteString("; ModuleID = 'xmcpp'\n")
	b.WriteString("source_filename = \"xmcpp\"\n")
	b.WriteString("target datalayout = \"e-m:o-p270:32:32-p271:32:32-p272:64:64-i64:64-i128:128-n32:64-S128-Fn32\"\n")
	b.WriteString("target triple = \"arm64-apple-macosx27.0.0\"\n\n")
	for _, s := range g.extraGlobals {
		if strings.Contains(s, " = type ") {
			b.WriteString(s)
		}
	}
	b.WriteString("\n")
	for _, s := range g.stringDefs {
		b.WriteString(s)
	}
	b.WriteString("\n")
	for _, s := range g.extraGlobals {
		if !strings.Contains(s, " = type ") {
			b.WriteString(s)
		}
	}
	b.WriteString("\n")
	for _, s := range g.globalDefs {
		b.WriteString(s)
	}
	b.WriteString("\n")
	for _, s := range g.fDecls {
		b.WriteString(s)
	}
	b.WriteString("\n")
	for _, s := range g.bodies {
		b.WriteString(s)
		b.WriteString("\n")
	}
	return b.String()
}

// ---------------------------------------------------------------------------
// Small helpers used by expr/stmt generation
// ---------------------------------------------------------------------------

func (g *gen) typeOf(e ast.Expr) *types.Type {
	if e == nil {
		return types.Unknown
	}
	if t, ok := g.info.Types[e]; ok && t != nil {
		return g.subst(t)
	}
	return types.Unknown
}

func (g *gen) funcDisplayName() string {
	fn := g.curFunc
	if fn == nil {
		return ""
	}
	name := fn.Name
	if name == "" && fn.Decl != nil {
		name = fn.Decl.Name
	}
	if fn.Receiver != nil && fn.IsCtor {
		name = fn.Receiver.Name
	}
	if fn.IsDtor && fn.Receiver != nil {
		name = "~" + fn.Receiver.Name
	}
	args := fn.TypeArgs
	if len(args) == 0 && fn.GenericOrigin != nil {
		args = fn.GenericOrigin.TypeArgs
	}
	ownGeneric := fn.Decl != nil && len(fn.Decl.TypeParams) > 0
	if fn.GenericOrigin != nil && fn.GenericOrigin.Decl != nil && len(fn.GenericOrigin.Decl.TypeParams) > 0 {
		ownGeneric = true
	}
	if ownGeneric && len(args) > 0 {
		parts := make([]string, 0, len(args))
		for _, a := range args {
			if a != nil {
				parts = append(parts, a.String())
			}
		}
		if len(parts) > 0 {
			name += "<" + strings.Join(parts, ", ") + ">"
		}
	}
	return name
}

func (g *gen) classDisplayName() string {
	fn := g.curFunc
	if fn == nil || fn.Receiver == nil {
		return ""
	}
	td := fn.Receiver
	name := td.Name
	args := fn.TypeArgs
	if len(args) == 0 && td.Sem != nil {
		args = td.Sem.Args
	}
	if len(args) == 0 && len(td.TypeParams) > 0 && g.curSubst != nil {
		for _, tp := range td.TypeParams {
			if at, ok := g.curSubst[tp.Name]; ok && at != nil {
				args = append(args, at)
			}
		}
	}
	if len(args) > 0 {
		parts := make([]string, 0, len(args))
		for _, a := range args {
			if a != nil {
				parts = append(parts, a.String())
			}
		}
		if len(parts) == len(args) && len(parts) > 0 {
			name += "<" + strings.Join(parts, ", ") + ">"
		}
	}
	return name
}

func (g *gen) subst(t *types.Type) *types.Type {
	if g.curSubst == nil || t == nil {
		return t
	}
	return substTypeVar(t, g.curSubst)
}

func (g *gen) substTypeArgs(args []*types.Type) []*types.Type {
	if len(args) == 0 {
		return args
	}
	out := make([]*types.Type, len(args))
	for i, a := range args {
		out[i] = g.subst(a)
	}
	return out
}

func (g *gen) resolveFunc(fn *checker.FuncInfo) *checker.FuncInfo {
	if fn == nil {
		return nil
	}
	if fn.Mangled != "" {
		return fn
	}
	generic := fn.GenericOrigin != nil || len(fn.TypeArgs) > 0 || (fn.Decl != nil && len(fn.Decl.TypeParams) > 0) || (fn.Receiver != nil && len(fn.Receiver.TypeParams) > 0)
	if !generic {
		return fn
	}
	origin := fn.GenericOrigin
	if origin == nil {
		origin = fn
	}
	args := fn.TypeArgs
	if len(args) == 0 {
		args = origin.TypeArgs
	}
	sp := g.specializeGenericFunc(origin, g.substTypeArgs(args))
	if sp != nil {
		return sp
	}
	return fn
}

func (g *gen) valueSize(t *types.Type) int64 {
	if t == nil || isRefType(t) {
		return 8
	}
	switch t.Kind {
	case types.KindBool, types.KindByte:
		return 1
	case types.KindF64:
		return 8
	case types.KindInt, types.KindUint, types.KindChar, types.KindEnum:
		switch t.IntBits() {
		case 8:
			return 1
		case 16:
			return 2
		case 32:
			return 4
		case 64:
			return 8
		case 128:
			return 16
		}
		return 4
	}
	return 8
}

func (g *gen) keyKind(t *types.Type) int64 {
	if t == nil {
		return 0
	}
	switch t.Kind {
	case types.KindBool:
		return 5
	case types.KindString, types.KindDecimal:
		return 3
	case types.KindF64:
		return 2
	case types.KindInt, types.KindChar, types.KindEnum:
		return 0
	case types.KindUint, types.KindByte:
		return 1
	}
	return 4
}

func runtimeTypeID(t *types.Type) int64 {
	if t == nil {
		return 18
	}
	switch t.Kind {
	case types.KindNil:
		return 0
	case types.KindPointer:
		return 26
	case types.KindBool:
		return 2
	case types.KindByte:
		return 13
	case types.KindF64:
		return 15
	case types.KindString:
		return 16
	case types.KindDecimal:
		return 17
	case types.KindChar:
		return 14
	case types.KindUnknown:
		return 18
	case types.KindEnum, types.KindClass, types.KindStruct, types.KindInterface:
		if td, ok := t.DeclType.(*checker.TypeDef); ok && td != nil {
			return td.TypeID
		}
		return 18
	case types.KindVector:
		return 19
	case types.KindMap:
		return 20
	case types.KindSet:
		return 21
	case types.KindOptional:
		return 22
	case types.KindArray:
		return 27
	case types.KindBuffer:
		return 28
	case types.KindChan:
		return 29
	}
	switch t.Kind {
	case types.KindInt:
		switch t.IntBits() {
		case 8:
			return 3
		case 16:
			return 4
		case 32:
			return 5
		case 64:
			return 6
		case 128:
			return 7
		}
	case types.KindUint:
		switch t.IntBits() {
		case 8:
			return 8
		case 16:
			return 9
		case 32:
			return 10
		case 64:
			return 11
		case 128:
			return 12
		}
	}
	return 18
}

var _ = math.Float64bits
var _ = strconv.Itoa
var _ = runtime.Caller
