package usage

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

var app = filepath.Join("..", "..", "testdata", "fixtures", "usage", "app")

// short writes a ref as file:line:col pkg.Symbol plus its notes, easy to compare by eye
func short(r Ref) string {
	s := fmt.Sprintf("%s:%d:%d %s.%s %s", r.File, r.Line, r.Col, r.Package, r.Symbol, r.Kind)
	if r.Alias != "" {
		s += " alias=" + r.Alias
	}
	if len(r.TypeArgs) > 0 {
		s += " args=" + strings.Join(r.TypeArgs, ",")
	}
	if len(r.Promoted) > 0 {
		s += " via=" + strings.Join(r.Promoted, ".")
	}
	if r.Form != "" {
		s += " form=" + r.Form
	}
	return s
}

// worked out by reading app/main.go and app/store/store.go, columns count a tab as one
var wantApp = []string{
	"main.go:13:6 example.com/kit.Base type",                                       // embedded in the local struct
	"main.go:17:11 example.com/kit.NewServer func",                                 // plain call
	"main.go:18:16 example.com/kit.Base.Hello method via=Base",                     // promoted through Server.Base
	"main.go:18:16 example.com/kit.Server.Base field form=embedded field",          // the embedding itself
	"main.go:18:27 example.com/kit.Base.ID field via=Base",                         // promoted field
	"main.go:18:27 example.com/kit.Server.Base field form=embedded field",          // same embedding again
	"main.go:19:13 example.com/kit.Server.Start method form=method value",          // s.Start not called here
	"main.go:21:16 example.com/kit.Server type",                                    // (*kit.Server)
	"main.go:21:24 example.com/kit.Server.Stop method form=method expression",      // (*kit.Server).Stop
	"main.go:25:16 example.com/kit.Base.Hello method via=Base",                     // promoted through the app's own embedding
	"main.go:27:11 example.com/kit.Box type args=string",                           // kit.Box[string]
	"main.go:27:23 example.com/kit.Box.Val field args=string",                      // Val: key in the literal
	"main.go:28:16 example.com/kit.Box.Get method args=string",                     // method of the instance maps to Box.Get
	"main.go:29:14 example.com/kit.Map func args=int,string",                       // type args inferred from strconv.Itoa
	"main.go:32:13 example.com/kit.Server type alias=example.com/kit.Handle",       // alias resolved to Server
	"main.go:33:13 example.com/kit.Box type alias=example.com/kit.IntBox args=int", // alias of Box[int]
	"main.go:34:16 example.com/kit.Server.Addr field",                              // through the alias typed var
	"main.go:34:25 example.com/kit.Box.Get method args=int",                        // ib.Get through IntBox
	"main.go:35:12 example.com/kit/clock.Clock type alias=example.com/kit.Clock",   // alias into another package of kit
	"main.go:36:16 example.com/kit/clock.Clock.Now method",                         // method of the alias target
	"store/store.go:8:17 example.com/kit.Map func args=int,int",                    // second package of the app
}

func TestLoadFixtureApp(t *testing.T) {
	res, err := Load(app, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Errors) > 0 {
		t.Fatalf("errors: %v", res.Errors)
	}
	if res.Module != "example.com/app" {
		t.Errorf("module = %q", res.Module)
	}
	var got []string
	for _, r := range res.Refs {
		got = append(got, short(r))
	}
	if strings.Join(got, "\n") != strings.Join(wantApp, "\n") {
		t.Errorf("refs differ\ngot:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(wantApp, "\n"))
	}
	for _, r := range res.Refs {
		if r.Module != "example.com/kit" || r.Version != "v1.0.0" || r.Replace != "../kit" {
			t.Errorf("%s: module %s %s replace %q", short(r), r.Module, r.Version, r.Replace)
		}
		if r.Symbol == "Unused" || strings.HasPrefix(r.Package, "example.com/app") {
			t.Errorf("should not be listed: %s", short(r))
		}
	}
}

// the four shapes the issue names, checked one by one so a failure says which one broke
func TestResolvesToDefiningSymbol(t *testing.T) {
	res, err := Load(app, Options{})
	if err != nil {
		t.Fatal(err)
	}
	at := func(line, col int) []string {
		var out []string
		for _, r := range res.Refs {
			if r.File == "main.go" && r.Line == line && r.Col == col {
				out = append(out, r.Package+"."+r.Symbol)
			}
		}
		return out
	}
	cases := []struct {
		name      string
		line, col int
		want      string
	}{
		{"embedded method on a kit type", 18, 16, "example.com/kit.Base.Hello example.com/kit.Server.Base"},
		{"embedded method on an app type", 25, 16, "example.com/kit.Base.Hello"},
		{"method value", 19, 13, "example.com/kit.Server.Start"},
		{"generic method on Box[string]", 28, 16, "example.com/kit.Box.Get"},
		{"generic func with inferred args", 29, 14, "example.com/kit.Map"},
		{"alias of a type", 32, 13, "example.com/kit.Server"},
		{"alias of an instance", 33, 13, "example.com/kit.Box"},
		{"alias into another package", 35, 12, "example.com/kit/clock.Clock"},
	}
	for _, c := range cases {
		if got := strings.Join(at(c.line, c.col), " "); got != c.want {
			t.Errorf("%s at main.go:%d:%d = %q, want %q", c.name, c.line, c.col, got, c.want)
		}
	}
}

func TestTestsOption(t *testing.T) {
	res, err := Load(app, Options{Tests: true})
	if err != nil {
		t.Fatal(err)
	}
	var extra []string
	n := 0
	for _, r := range res.Refs {
		if r.File == "main_test.go" {
			extra = append(extra, short(r))
		} else {
			n++
		}
	}
	// main.go is in both the plain and the test variant of the package, it must not count twice
	if n != len(wantApp) {
		t.Errorf("non test refs = %d, want %d", n, len(wantApp))
	}
	want := []string{
		"main_test.go:10:16 example.com/kit.NewServer func",
		"main_test.go:10:30 example.com/kit.Server.Stop method",
	}
	if strings.Join(extra, "\n") != strings.Join(want, "\n") {
		t.Errorf("test refs:\n%s", strings.Join(extra, "\n"))
	}
}

func TestBrokenModuleReportsErrors(t *testing.T) {
	res, err := Load(filepath.Join("..", "..", "testdata", "fixtures", "broken"), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Errors) == 0 {
		t.Fatal("type errors not reported")
	}
}

func TestTextAndCounts(t *testing.T) {
	res, err := Load(app, Options{})
	if err != nil {
		t.Fatal(err)
	}
	syms, mods := Counts(res)
	// Base NewServer Base.Hello Server.Base Base.ID Server.Start Server Server.Stop
	// Box Box.Val Box.Get Map Server.Addr clock.Clock clock.Clock.Now
	if syms != 15 || mods != 1 {
		t.Errorf("counts = %d symbols %d modules, want 15 and 1", syms, mods)
	}
	var b strings.Builder
	if err := Text(&b, res); err != nil {
		t.Fatal(err)
	}
	out := b.String()
	for _, want := range []string{
		"main.go:18:16        example.com/kit@v1.0.0  kit.Base.Hello    method  promoted via Base\n",
		"main.go:33:13        example.com/kit@v1.0.0  kit.Box           type    written as example.com/kit.IntBox; [int]\n",
		"main.go:34:16        example.com/kit@v1.0.0  kit.Server.Addr   field\n",
		"\n21 references to 15 symbols of 1 module\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
}
