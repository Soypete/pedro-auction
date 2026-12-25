package server

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/Soypete/pedro-auction/internal/auction"
	"github.com/Soypete/pedro-auction/internal/auctiontest"
)

// TestPiHasEveryHostAction fails when the server accepts a host action, or the
// host page sends one, that Pi has no tool for.
func TestPiHasEveryHostAction(t *testing.T) {
	raw, err := os.ReadFile("../../pi/tools.json")
	if err != nil {
		t.Fatal(err)
	}
	var tools []struct {
		Name       string
		Parameters struct{ Properties map[string]any }
	}
	if err := json.Unmarshal(raw, &tools); err != nil {
		t.Fatal(err)
	}
	params := map[string]bool{"action": true} // set from the tool's name
	var names []string
	for _, tool := range tools {
		if !strings.HasPrefix(tool.Name, "read_") {
			names = append(names, tool.Name)
			for p := range tool.Parameters.Properties {
				params[p] = true
			}
		}
	}
	slices.Sort(names)

	accepted := acceptedActions(t)
	if !slices.Equal(names, accepted) {
		t.Errorf("Pi's tools:\n%q\nactions the server accepts:\n%q", names, accepted)
	}
	for _, sent := range pageActions(t) {
		if !slices.Contains(names, sent) {
			t.Errorf("the host page sends %q, which Pi cannot", sent)
		}
	}
	for f := range reflect.TypeFor[actionRequest]().Fields() {
		if name := f.Tag.Get("json"); !params[name] {
			t.Errorf("no Pi tool can send the field %q", name)
		}
	}
	a, err := New(discard{}, nil, Setup{Players: auctiontest.Guests(t)}, func() int64 { return 0 })
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		if err := a.Do(auction.Command{Action: name}); err != nil && strings.Contains(err.Error(), "Unknown action") {
			t.Errorf("tool %s: %v", name, err)
		}
	}
}

type discard struct{}

func (discard) Append(...auction.Event) error { return nil }

// acceptedActions reads the source of the rules and the server for everything a
// command's Action is compared with, in a switch or an ==.
func acceptedActions(t *testing.T) []string {
	t.Helper()
	values := map[string]string{}
	var compared []ast.Expr
	isAction := func(e ast.Expr) bool {
		sel, ok := e.(*ast.SelectorExpr)
		return ok && sel.Sel.Name == "Action"
	}
	for _, dir := range []string{"../auction", "."} {
		files, err := fs.Glob(os.DirFS(dir), "*.go")
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range files {
			if strings.HasSuffix(name, "_test.go") {
				continue
			}
			file, err := parser.ParseFile(token.NewFileSet(), dir+"/"+name, nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			ast.Inspect(file, func(n ast.Node) bool {
				switch n := n.(type) {
				case *ast.ValueSpec:
					for i, v := range n.Values {
						if lit, ok := v.(*ast.BasicLit); ok && lit.Kind == token.STRING {
							values[n.Names[i].Name], _ = strconv.Unquote(lit.Value)
						}
					}
				case *ast.SwitchStmt:
					if isAction(n.Tag) {
						for _, c := range n.Body.List {
							compared = append(compared, c.(*ast.CaseClause).List...)
						}
					}
				case *ast.BinaryExpr:
					if n.Op == token.EQL && isAction(n.X) {
						compared = append(compared, n.Y)
					}
				}
				return true
			})
		}
	}
	found := map[string]bool{}
	for _, e := range compared {
		if sel, ok := e.(*ast.SelectorExpr); ok {
			e = sel.Sel
		}
		switch e := e.(type) {
		case *ast.BasicLit:
			s, _ := strconv.Unquote(e.Value)
			found[s] = true
		case *ast.Ident:
			if values[e.Name] == "" {
				t.Fatalf("cannot tell what action %s is", e.Name)
			}
			found[values[e.Name]] = true
		default:
			t.Fatalf("cannot read an action from %T", e)
		}
	}
	return slices.Sorted(maps.Keys(found))
}

// pageActions finds the action names in the host page's sendAction calls.
func pageActions(t *testing.T) []string {
	t.Helper()
	call := regexp.MustCompile(`[sS]endAction\(([^,)]*)`)
	name := regexp.MustCompile(`'([a-z_]+)'`)
	var found []string
	for _, file := range []string{"host.js", "host-caller.js", "host-panels.js", "host-link.js"} {
		src, err := os.ReadFile("../../web/static/" + file)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range call.FindAllStringSubmatch(string(src), -1) {
			for _, n := range name.FindAllStringSubmatch(c[1], -1) {
				found = append(found, n[1])
			}
		}
	}
	if len(found) < 10 {
		t.Fatalf("found only %q in the host page", found)
	}
	return found
}
