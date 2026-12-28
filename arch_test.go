package main

import (
	"bufio"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"hop/config"
	"hop/internal/repository/helper"
)

type parsedGoFile struct {
	rel  string
	file *ast.File
	fset *token.FileSet
}

func walkNonTestGoFiles(t *testing.T) []parsedGoFile {
	t.Helper()
	var files []parsedGoFile
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", ".mygo", "build", "docs", "locales", "node_modules", "resources":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		fset := token.NewFileSet()
		f, parseErr := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if parseErr != nil {
			return parseErr
		}
		files = append(files, parsedGoFile{rel: filepath.ToSlash(path), file: f, fset: fset})
		return nil
	})
	if err != nil {
		t.Fatalf("walk Go sources: %v", err)
	}
	return files
}

func importPaths(f *ast.File) []string {
	out := make([]string, 0, len(f.Imports))
	for _, imp := range f.Imports {
		if v, err := strconv.Unquote(imp.Path.Value); err == nil {
			out = append(out, v)
		}
	}
	return out
}

// TestArchitectureLayerBoundaries enforces handler -> service -> repository and
// keeps internal/model pure data types without methods or repo imports.
func TestArchitectureLayerBoundaries(t *testing.T) {
	for _, src := range walkNonTestGoFiles(t) {
		imports := importPaths(src.file)
		switch {
		case strings.HasPrefix(src.rel, "internal/model/"):
			for _, imp := range imports {
				if strings.HasPrefix(imp, "hop/") {
					t.Errorf("%s: internal/model must not import %q", src.rel, imp)
				}
			}
			for _, decl := range src.file.Decls {
				fn, ok := decl.(*ast.FuncDecl)
				if ok && fn.Recv != nil {
					t.Errorf("%s: internal/model must not define method %s", src.rel, fn.Name.Name)
				}
			}
		case strings.HasPrefix(src.rel, "internal/repository/"):
			for _, imp := range imports {
				if strings.HasPrefix(imp, "hop/internal/service") || strings.HasPrefix(imp, "hop/internal/handler") {
					t.Errorf("%s: repository layer must not import %q", src.rel, imp)
				}
			}
		case strings.HasPrefix(src.rel, "internal/service/"):
			for _, imp := range imports {
				if strings.HasPrefix(imp, "hop/internal/handler") || imp == "github.com/egoist/mygo/ui" {
					t.Errorf("%s: service layer must not import %q", src.rel, imp)
				}
			}
		case strings.HasPrefix(src.rel, "internal/handler/"):
			for _, imp := range imports {
				if strings.HasPrefix(imp, "hop/internal/repository") {
					t.Errorf("%s: handler layer must not import repository package %q directly", src.rel, imp)
				}
			}
		case strings.HasPrefix(src.rel, "internal/mcp/"):
			for _, imp := range imports {
				if strings.HasPrefix(imp, "hop/internal/repository") || strings.HasPrefix(imp, "hop/internal/handler") || imp == "github.com/egoist/mygo" || strings.HasPrefix(imp, "github.com/egoist/mygo/") {
					t.Errorf("%s: mcp layer must not import %q", src.rel, imp)
				}
			}
		}
	}
}

// TestHandlerDesignSystemInvariants forbids raw MyGo button/segmented widgets,
// .Loop() continuous view rebuilds, and raw numeric FontSize/FontWeight
// literals in internal/handler.
func TestHandlerDesignSystemInvariants(t *testing.T) {
	forbiddenUI := map[string]bool{
		"Button":        true,
		"PrimaryButton": true,
		"Segmented":     true,
	}
	for _, src := range walkNonTestGoFiles(t) {
		if !strings.HasPrefix(src.rel, "internal/handler/") {
			continue
		}
		ast.Inspect(src.file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			if pkg, ok := sel.X.(*ast.Ident); ok && pkg.Name == "ui" && forbiddenUI[sel.Sel.Name] {
				t.Errorf("%s: use Hop controls instead of ui.%s", src.fset.Position(call.Pos()), sel.Sel.Name)
			}
			if sel.Sel.Name == "Loop" {
				t.Errorf("%s: do not use .Loop(); animate continuous drawings in Draw with p.Now() + p.AnimationFrame()", src.fset.Position(call.Pos()))
			}
			if (sel.Sel.Name == "FontSize" || sel.Sel.Name == "FontWeight") && len(call.Args) == 1 {
				if lit, ok := call.Args[0].(*ast.BasicLit); ok && (lit.Kind == token.INT || lit.Kind == token.FLOAT) {
					t.Errorf("%s: %s(%s) uses a raw number; use a constant from style.go", src.fset.Position(call.Pos()), sel.Sel.Name, lit.Value)
				}
			}
			return true
		})
	}
}

// TestNoGlobalHTTPMutationAndDirectSubscription forbids mutating
// http.DefaultTransport/http.DefaultClient globally and keeps subscription
// downloads free of ProxyFromEnvironment.
func TestNoGlobalHTTPMutationAndDirectSubscription(t *testing.T) {
	for _, src := range walkNonTestGoFiles(t) {
		ast.Inspect(src.file, func(n ast.Node) bool {
			if assign, ok := n.(*ast.AssignStmt); ok {
				for _, lhs := range assign.Lhs {
					if referencesGlobalHTTP(lhs) {
						t.Errorf("%s: must not mutate http.DefaultTransport or http.DefaultClient", src.fset.Position(lhs.Pos()))
					}
				}
			}
			if strings.HasPrefix(src.rel, "internal/repository/subscription/") {
				if sel, ok := n.(*ast.SelectorExpr); ok && sel.Sel.Name == "ProxyFromEnvironment" {
					t.Errorf("%s: subscription downloads must stay direct and never use ProxyFromEnvironment", src.fset.Position(sel.Pos()))
				}
			}
			return true
		})
	}
}

func referencesGlobalHTTP(expr ast.Expr) bool {
	found := false
	ast.Inspect(expr, func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		if pkg, ok := sel.X.(*ast.Ident); ok && pkg.Name == "http" &&
			(sel.Sel.Name == "DefaultTransport" || sel.Sel.Name == "DefaultClient") {
			found = true
			return false
		}
		return true
	})
	return found
}

// TestPrivilegedAndOtherClientConfinement confines OS privilege/network tools
// to their designated repository packages and forbids touching other Clash
// clients or invoking sudo anywhere in app code.
func TestPrivilegedAndOtherClientConfinement(t *testing.T) {
	for _, src := range walkNonTestGoFiles(t) {
		for _, imp := range importPaths(src.file) {
			if imp == "golang.org/x/sys/windows/registry" &&
				!strings.HasPrefix(src.rel, "internal/repository/sysproxy/") &&
				!strings.HasPrefix(src.rel, "internal/repository/helper/") {
				t.Errorf("%s: Windows registry access is confined to sysproxy and helper packages", src.rel)
			}
		}
		ast.Inspect(src.file, func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			val, err := strconv.Unquote(lit.Value)
			if err != nil {
				return true
			}
			lower := strings.ToLower(val)
			for _, other := range []string{"clash-verge", "mihomo-party", "io.github.clash-verge-rev"} {
				if strings.Contains(lower, other) {
					t.Errorf("%s: must never reference another client (%q)", src.fset.Position(lit.Pos()), val)
				}
			}
			if val == "sudo" || val == "/usr/bin/sudo" {
				t.Errorf("%s: app code must never invoke sudo", src.fset.Position(lit.Pos()))
			}
			for _, killer := range []string{"pkill", "/usr/bin/pkill", "killall", "/usr/bin/killall", "taskkill", "taskkill.exe"} {
				if lower == killer {
					t.Errorf("%s: never kill processes by name (%q); use mihomo.ReapStale on Hop's own pid file", src.fset.Position(lit.Pos()), val)
				}
			}
			for _, clip := range []string{"pbcopy", "/usr/bin/pbcopy", "pbpaste", "/usr/bin/pbpaste", "xclip", "xsel", "wl-copy"} {
				if lower == clip {
					t.Errorf("%s: never shell out to clipboard binary %q; use MyGo's c.WriteClipboard", src.fset.Position(lit.Pos()), val)
				}
			}
			if (val == "networksetup" || val == "/usr/sbin/networksetup") &&
				!strings.HasPrefix(src.rel, "internal/repository/netservice/") &&
				!strings.HasPrefix(src.rel, "internal/repository/sysdns/") {
				t.Errorf("%s: networksetup is confined to netservice and sysdns packages", src.fset.Position(lit.Pos()))
			}
			if (val == "launchctl" || val == "/bin/launchctl" || val == "osascript" || val == "/usr/bin/osascript") &&
				!strings.HasPrefix(src.rel, "internal/repository/helper/") {
				t.Errorf("%s: %s is confined to internal/repository/helper", src.fset.Position(lit.Pos()), val)
			}
			return true
		})
	}
}

// TestDependencyAndCoreVersionPins verifies the WebSocket dependency choice and
// keeps go.mod's mihomo module version aligned with mihomo.version.
func TestDependencyAndCoreVersionPins(t *testing.T) {
	goMod, err := os.ReadFile("go.mod")
	if err != nil {
		t.Fatalf("read go.mod: %v", err)
	}
	var hasCoderWS bool
	var goModMihomo string
	scanner := bufio.NewScanner(strings.NewReader(string(goMod)))
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 2 {
			continue
		}
		switch fields[0] {
		case "github.com/coder/websocket":
			hasCoderWS = true
		case "github.com/lxzan/gws", "github.com/gorilla/websocket":
			t.Errorf("go.mod must use github.com/coder/websocket, not %s", fields[0])
		case "github.com/metacubex/mihomo":
			goModMihomo = fields[1]
		}
	}
	if !hasCoderWS {
		t.Error("go.mod must depend on github.com/coder/websocket")
	}

	pinned, err := os.ReadFile("mihomo.version")
	if err != nil {
		t.Fatalf("read mihomo.version: %v", err)
	}
	var pinnedVersion string
	for _, line := range strings.Split(string(pinned), "\n") {
		if rest, ok := strings.CutPrefix(strings.TrimSpace(line), "MIHOMO_VERSION="); ok {
			pinnedVersion = strings.TrimSpace(rest)
		}
	}
	if pinnedVersion == "" || goModMihomo != pinnedVersion {
		t.Errorf("go.mod mihomo (%q) must match mihomo.version MIHOMO_VERSION (%q)", goModMihomo, pinnedVersion)
	}
}

// TestInstancePortsAndLANBoundary enforces loopback-only disjoint instance
// ports, dev helper isolation, and private-only helper.LANSources.
func TestInstancePortsAndLANBoundary(t *testing.T) {
	if config.Development.UsesHelper || !config.Development.IsDev {
		t.Errorf("config.Development = %+v, want UsesHelper=false and IsDev=true", config.Development)
	}
	if !config.Release.UsesHelper || config.Release.IsDev {
		t.Errorf("config.Release = %+v, want UsesHelper=true and IsDev=false", config.Release)
	}

	seenPorts := map[int]string{17891: "integration-mixed", 19091: "integration-controller", 17854: "integration-nodedns", 19096: "integration-mcp"}
	checkPort := func(label string, port int) {
		if prev, exists := seenPorts[port]; exists {
			t.Errorf("port %d collides between %s and %s", port, prev, label)
		}
		seenPorts[port] = label
	}
	for name, inst := range map[string]config.Instance{"release": config.Release, "dev": config.Development} {
		checkPort(name+"-mixed", inst.MixedPort)
		for kind, addr := range map[string]string{"controller": inst.ControllerAddr, "nodedns": inst.NodeDNSAddr, "mcp": inst.MCPAddr} {
			host, rawPort, err := net.SplitHostPort(addr)
			if err != nil {
				t.Fatalf("%s %s addr %q invalid: %v", name, kind, addr, err)
			}
			if host != "127.0.0.1" {
				t.Errorf("%s %s addr %q must bind loopback 127.0.0.1", name, kind, addr)
			}
			port, err := strconv.Atoi(rawPort)
			if err != nil {
				t.Fatalf("%s %s port %q invalid: %v", name, kind, rawPort, err)
			}
			checkPort(name+"-"+kind, port)
		}
	}

	if len(helper.LANSources) == 0 {
		t.Fatal("helper.LANSources must not be empty")
	}
	for _, raw := range helper.LANSources {
		prefix, err := netip.ParsePrefix(raw)
		if err != nil {
			t.Errorf("helper.LANSources entry %q invalid: %v", raw, err)
			continue
		}
		addr := prefix.Masked().Addr()
		if prefix.Bits() == 0 || (!addr.IsLoopback() && !addr.IsPrivate() && !addr.IsLinkLocalUnicast()) {
			t.Errorf("helper.LANSources entry %q must be strictly loopback, private, or link-local", raw)
		}
	}
}
