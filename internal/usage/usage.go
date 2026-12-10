// Package usage lists every dependency symbol a go module references, with file and line
package usage

import (
	"fmt"
	"go/ast"
	"go/types"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"golang.org/x/tools/go/packages"
)

// Ref is one place in the project that uses one dependency symbol
type Ref struct {
	File     string   `json:"file"` // slash path relative to the project root
	Line     int      `json:"line"`
	Col      int      `json:"col"`
	Module   string   `json:"module"`            // module that defines the symbol, "std" for the standard library
	Version  string   `json:"version,omitempty"` // version from go.mod, empty for std
	Replace  string   `json:"replace,omitempty"` // replace target when go.mod has one
	Package  string   `json:"package"`           // package that defines the symbol
	Symbol   string   `json:"symbol"`            // Name or Type.Member
	Kind     string   `json:"kind"`              // func, method, type, field, var, const
	Alias    string   `json:"alias,omitempty"`   // package path and name as written when that name is an alias
	TypeArgs []string `json:"type_args,omitempty"`
	Promoted []string `json:"promoted,omitempty"` // embedded fields walked to reach a promoted field or method
	Form     string   `json:"form,omitempty"`     // method value, method expression, or embedded field (implicit)
}

// Result is the usage of one module
type Result struct {
	Module string   `json:"module"`
	Dir    string   `json:"dir"`
	Refs   []Ref    `json:"refs"`
	Errors []string `json:"errors,omitempty"` // load or type errors, refs may be missing when set
}

// Options changes what Load looks at
type Options struct {
	Tests bool     // also scan _test.go files
	Env   []string // extra environment for go list
}

// Load type checks the module in dir and lists its references into other modules
func Load(dir string, opt Options) (*Result, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	cfg := &packages.Config{
		Mode: packages.NeedName | packages.NeedFiles | packages.NeedSyntax | packages.NeedTypes |
			packages.NeedTypesInfo | packages.NeedImports | packages.NeedDeps | packages.NeedModule,
		Dir:   abs,
		Env:   append(os.Environ(), opt.Env...),
		Tests: opt.Tests,
	}
	pkgs, err := packages.Load(cfg, "./...")
	if err != nil {
		return nil, fmt.Errorf("load %s: %w", dir, err)
	}
	res := &Result{Dir: abs, Refs: []Ref{}}
	mods := map[string]*packages.Module{} // package path -> module, nil for std
	packages.Visit(pkgs, nil, func(p *packages.Package) {
		mods[p.PkgPath] = p.Module
	})
	seen := map[string]bool{}
	for _, p := range pkgs {
		if p.Module == nil || !p.Module.Main {
			continue // not our code
		}
		res.Module = p.Module.Path
		for _, e := range p.Errors {
			res.Errors = append(res.Errors, e.Error())
		}
		if p.TypesInfo == nil {
			continue
		}
		w := &walker{pkg: p, mods: mods, root: abs, seen: seen}
		for _, f := range p.Syntax {
			w.file(f)
		}
		res.Refs = append(res.Refs, w.refs...)
	}
	sort.Slice(res.Refs, func(i, j int) bool {
		a, b := res.Refs[i], res.Refs[j]
		if a.File != b.File {
			return a.File < b.File
		}
		if a.Line != b.Line {
			return a.Line < b.Line
		}
		if a.Col != b.Col {
			return a.Col < b.Col
		}
		return a.Package+"."+a.Symbol < b.Package+"."+b.Symbol
	})
	res.Errors = dedupe(res.Errors) // test variants repeat the same error
	return res, nil
}

type walker struct {
	pkg  *packages.Package
	mods map[string]*packages.Module
	root string
	seen map[string]bool // file:line:col:symbol, test variants load the same file twice
	refs []Ref
}

func (w *walker) file(f *ast.File) {
	name := w.pkg.Fset.Position(f.Pos()).Filename
	rel, err := filepath.Rel(w.root, name)
	if err != nil || strings.HasPrefix(rel, "..") {
		return // generated file outside the project, eg the test main
	}
	info := w.pkg.TypesInfo
	sels := map[*ast.Ident]*ast.SelectorExpr{} // x.Sel -> the selector
	called := map[ast.Expr]bool{}              // expressions in call position
	keys := map[*ast.Ident]*ast.CompositeLit{} // field keys in T{Key: v}
	ast.Inspect(f, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.SelectorExpr:
			sels[x.Sel] = x
		case *ast.CallExpr:
			called[ast.Unparen(x.Fun)] = true
		case *ast.CompositeLit:
			for _, e := range x.Elts {
				if kv, ok := e.(*ast.KeyValueExpr); ok {
					if id, ok := kv.Key.(*ast.Ident); ok {
						keys[id] = x
					}
				}
			}
		}
		return true
	})
	ids := make([]*ast.Ident, 0, len(info.Uses))
	for id := range info.Uses {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i].Pos() < ids[j].Pos() })
	for _, id := range ids {
		if id.Pos() < f.Pos() || id.Pos() > f.End() {
			continue // ident from another file of the package
		}
		obj := info.Uses[id]
		if sel, ok := sels[id]; ok {
			if s := info.Selections[sel]; s != nil {
				w.selection(id, sel, s, called[sel])
				continue
			}
		}
		switch o := obj.(type) {
		case *types.Var:
			if o.IsField() {
				owner := types.Type(nil)
				if lit := keys[id]; lit != nil {
					owner = info.TypeOf(lit) // T in T{Key: v}
				}
				w.field(id, o, owner, nil, "")
				continue
			}
			w.add(id, o.Pkg(), o.Name(), "var", "", nil)
		case *types.Const:
			w.add(id, o.Pkg(), o.Name(), "const", "", nil)
		case *types.Func:
			w.add(id, o.Pkg(), funcName(o), funcKind(o), "", typeArgs(info, id))
		case *types.TypeName:
			w.typeName(id, o)
		}
	}
}

// selection handles x.f where x is a value or a type, not a package
func (w *walker) selection(id *ast.Ident, sel *ast.SelectorExpr, s *types.Selection, isCall bool) {
	path := s.Index()
	t := s.Recv()
	var promoted []string
	for _, i := range path[:len(path)-1] { // walk the embedded fields first
		st, ok := deref(t).Underlying().(*types.Struct)
		if !ok {
			break // promoted through an embedded interface, nothing to walk
		}
		f := st.Field(i)
		promoted = append(promoted, f.Name())
		w.field(id, f, t, nil, "embedded field") // dropping the embedding breaks this line too
		t = f.Type()
	}
	switch o := s.Obj().(type) {
	case *types.Var:
		w.field(id, o, t, promoted, "")
	case *types.Func:
		form := ""
		switch {
		case s.Kind() == types.MethodExpr:
			form = "method expression"
		case !isCall:
			form = "method value"
		}
		before := len(w.refs)
		w.add(id, o.Pkg(), funcName(o), "method", form, namedArgs(t))
		if len(w.refs) > before {
			w.refs[len(w.refs)-1].Promoted = promoted
		}
	}
}

// field adds a struct field use, owner is the struct type it was selected from
func (w *walker) field(id *ast.Ident, f *types.Var, owner types.Type, promoted []string, form string) {
	name := f.Name()
	var args []string
	if n := named(owner); n != nil && n.Obj().Pkg() == f.Pkg() {
		name = n.Origin().Obj().Name() + "." + name
		args = namedArgs(n)
	}
	before := len(w.refs)
	w.add(id, f.Pkg(), name, "field", form, args)
	if len(w.refs) > before {
		w.refs[len(w.refs)-1].Promoted = promoted
	}
}

// typeName resolves an alias to the named type it stands for
func (w *walker) typeName(id *ast.Ident, o *types.TypeName) {
	args := typeArgs(w.pkg.TypesInfo, id)
	if !o.IsAlias() {
		w.add(id, o.Pkg(), o.Name(), "type", "", args)
		return
	}
	n := named(o.Type())
	if n == nil || n.Obj().Pkg() == nil {
		w.add(id, o.Pkg(), o.Name(), "type", "", args) // alias of an unnamed type, the alias is the symbol
		return
	}
	alias := ""
	if o.Pkg() != nil {
		alias = o.Pkg().Path() + "." + o.Name() // removing the alias breaks this line even if the target stays
	}
	if w.isDep(o.Pkg()) || w.isDep(n.Obj().Pkg()) {
		w.addRef(id, n.Obj().Pkg(), n.Origin().Obj().Name(), "type", "", alias, namedArgs(n))
	}
}

// add records the symbol if its package lives outside the main module
func (w *walker) add(id *ast.Ident, pkg *types.Package, symbol, kind, form string, args []string) {
	if !w.isDep(pkg) {
		return
	}
	w.addRef(id, pkg, symbol, kind, form, "", args)
}

func (w *walker) addRef(id *ast.Ident, pkg *types.Package, symbol, kind, form, alias string, args []string) {
	pos := w.pkg.Fset.Position(id.Pos())
	rel, _ := filepath.Rel(w.root, pos.Filename)
	rel = filepath.ToSlash(rel)
	key := fmt.Sprintf("%s:%d:%d:%s.%s", rel, pos.Line, pos.Column, pkg.Path(), symbol)
	if w.seen[key] {
		return
	}
	w.seen[key] = true
	r := Ref{
		File: rel, Line: pos.Line, Col: pos.Column,
		Package: pkg.Path(), Symbol: symbol, Kind: kind,
		Form: form, Alias: alias, TypeArgs: args,
		Module: "std",
	}
	if m := w.mods[pkg.Path()]; m != nil {
		r.Module, r.Version = m.Path, m.Version
		if m.Replace != nil {
			r.Replace = m.Replace.Path
		}
	}
	w.refs = append(w.refs, r)
}

// isDep is true for packages of other non std modules
func (w *walker) isDep(pkg *types.Package) bool {
	if pkg == nil {
		return false // universe: int, len, error
	}
	m := w.mods[pkg.Path()]
	return m != nil && !m.Main
}

func funcName(f *types.Func) string {
	f = f.Origin() // the declared method, not the one on Box[string]
	sig, _ := f.Type().(*types.Signature)
	if sig == nil || sig.Recv() == nil {
		return f.Name()
	}
	if n := named(sig.Recv().Type()); n != nil {
		return n.Origin().Obj().Name() + "." + f.Name()
	}
	return f.Name() // method of an unnamed interface
}

func funcKind(f *types.Func) string {
	if sig, _ := f.Type().(*types.Signature); sig != nil && sig.Recv() != nil {
		return "method"
	}
	return "func"
}

// named strips pointers and aliases and returns the named type, or nil
func named(t types.Type) *types.Named {
	if t == nil {
		return nil
	}
	n, _ := deref(t).(*types.Named)
	return n
}

func deref(t types.Type) types.Type {
	t = types.Unalias(t)
	if p, ok := t.Underlying().(*types.Pointer); ok && !isNamed(t) {
		return types.Unalias(p.Elem())
	}
	return t
}

func isNamed(t types.Type) bool {
	_, ok := t.(*types.Named)
	return ok
}

// namedArgs gives the type arguments of an instance like Box[int]
func namedArgs(t types.Type) []string {
	n := named(t)
	if n == nil || n.TypeArgs().Len() == 0 {
		return nil
	}
	var out []string
	for i := 0; i < n.TypeArgs().Len(); i++ {
		out = append(out, types.TypeString(n.TypeArgs().At(i), qualifier))
	}
	return out
}

// typeArgs gives the type arguments go/types inferred or read at id
func typeArgs(info *types.Info, id *ast.Ident) []string {
	inst, ok := info.Instances[id]
	if !ok || inst.TypeArgs == nil {
		return nil
	}
	var out []string
	for i := 0; i < inst.TypeArgs.Len(); i++ {
		out = append(out, types.TypeString(inst.TypeArgs.At(i), qualifier))
	}
	return out
}

func qualifier(p *types.Package) string { return p.Path() }

func dedupe(xs []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, x := range xs {
		if !seen[x] {
			seen[x] = true
			out = append(out, x)
		}
	}
	return out
}
