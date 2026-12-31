package main

import (
	"flag"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Mohamed-Kilany/firegate/internal/engine"
	"github.com/Mohamed-Kilany/firegate/internal/format"
	"github.com/Mohamed-Kilany/firegate/internal/home"
	"github.com/Mohamed-Kilany/firegate/internal/importer"
	"github.com/Mohamed-Kilany/firegate/internal/mcp"
	"github.com/Mohamed-Kilany/firegate/internal/report"
	"github.com/Mohamed-Kilany/firegate/internal/server"
	"github.com/Mohamed-Kilany/firegate/internal/stubapi"
)

var version = "0.2.0"

func main() { os.Exit(run(os.Args[1:])) }

func run(args []string) int {
	if len(args) == 0 {
		// Double-clicked exe / bare `firegate`: open the UI on the
		// latest known workspace (see defaultWorkspace).
		return cmdUI(nil)
	}
	switch args[0] {
	case "run":
		return cmdRun(args[1:])
	case "validate":
		return cmdValidate(args[1:])
	case "stub":
		return cmdStub(args[1:])
	case "ui":
		return cmdUI(args[1:])
	case "mcp":
		return cmdMCP(args[1:])
	case "import":
		return cmdImport(args[1:])
	case "init":
		return cmdInit(args[1:])
	case "version", "--version", "-v":
		fmt.Println("firegate", version)
		return 0
	case "help", "--help", "-h":
		usage()
		return 0
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n", args[0])
		usage()
		return 2
	}
}

func usage() {
	fmt.Print(`FireGate — API contract and flow verification gate. No code, no Gherkin.

Usage:
  firegate              open the UI on the latest known workspace
                        (double-clicking firegate.exe does this)
  firegate run [path] [--env NAME] [--tags a,b] [--var k=v] [--seed N]
                      [--parallel N] [--report console,junit,html,json]
                      [--report-dir DIR] [--fail-fast]
  firegate validate [path]
  firegate init [dir] [--name NAME]
  firegate ui [--port N] [--no-open]
  firegate mcp [--start] [--workspace DIR]
  firegate import postman|openapi|curl <file> [--out DIR]
  firegate version

Exit codes: 0 = gate passed, 1 = verification failed, 2 = usage/config error.
`)
}

func workspaceArg(fs *flag.FlagSet) string {
	if fs.NArg() > 0 {
		return fs.Arg(0)
	}
	return "."
}

// resolveWorkspace: arg may be workspace dir, suite file, or dir inside workspace.
func resolveWorkspace(arg string) (root string, suiteFile string, err error) {
	info, statErr := os.Stat(arg)
	if statErr == nil && !info.IsDir() {
		abs, _ := filepath.Abs(arg)
		root, err = format.FindWorkspaceRoot(filepath.Dir(abs))
		if err != nil {
			return "", "", err
		}
		rel, _ := filepath.Rel(root, abs)
		return root, rel, nil
	}
	root, err = format.FindWorkspaceRoot(arg)
	return root, "", err
}

func cmdValidate(args []string) int {
	fs := flag.NewFlagSet("validate", flag.ContinueOnError)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	root, suiteFile, err := resolveWorkspace(workspaceArg(fs))
	if err != nil {
		fmt.Fprintln(os.Stderr, "firegate:", err)
		return 2
	}
	_ = home.RememberWorkspace(root)
	ws, issues := format.Load(root)
	if suiteFile != "" {
		// validate whole workspace anyway; note the target
		_ = ws
	}
	for _, i := range issues {
		fmt.Println(i.String())
	}
	if format.HasErrors(issues) {
		fmt.Fprintf(os.Stderr, "validate: FAILED (%s)\n", root)
		return 2
	}
	fmt.Printf("validate: OK — %d suite(s) in %s\n", len(ws.Suites), root)
	return 0
}

func cmdInit(args []string) int {
	fs := flag.NewFlagSet("init", flag.ContinueOnError)
	name := fs.String("name", "", "workspace name")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	dir := workspaceArg(fs)
	abs, _ := filepath.Abs(dir)
	if err := format.Init(abs, *name); err != nil {
		fmt.Fprintln(os.Stderr, "firegate:", err)
		return 2
	}
	_ = home.RememberWorkspace(abs)
	fmt.Printf("created FireGate workspace in %s\nNext: firegate validate %s && firegate run --env local %s\n", abs, dir, dir)
	return 0
}

type varFlags map[string]any

func (v varFlags) String() string { return fmt.Sprintf("%v", map[string]any(v)) }
func (v varFlags) Set(s string) error {
	k, val, ok := strings.Cut(s, "=")
	if !ok {
		return fmt.Errorf("--var expects key=value, got %q", s)
	}
	if n, err := strconv.Atoi(val); err == nil {
		v[k] = n
	} else if val == "true" || val == "false" {
		v[k] = val == "true"
	} else {
		v[k] = val
	}
	return nil
}

func cmdRun(args []string) int {
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	env := fs.String("env", "", "environment name")
	tags := fs.String("tags", "", "comma-separated tags")
	seed := fs.Int64("seed", 0, "random seed (0 = random, recorded in report)")
	parallel := fs.Int("parallel", 1, "parallel suites")
	reportFlag := fs.String("report", "console", "comma-separated: console,junit,html,json")
	reportDir := fs.String("report-dir", "reports", "directory for report files")
	failFast := fs.Bool("fail-fast", false, "stop at first failing suite")
	varsFlag := varFlags{}
	fs.Var(varsFlag, "var", "variable override key=value (repeatable)")
	// allow flags before or after the path argument
	args = reorderArgs(args)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	root, suiteFile, err := resolveWorkspace(workspaceArg(fs))
	if err != nil {
		fmt.Fprintln(os.Stderr, "firegate:", err)
		return 2
	}
	_ = home.RememberWorkspace(root)
	ws, issues := format.Load(root)
	for _, i := range issues {
		if i.Warning && (suiteFile == "" || i.File == suiteFile) {
			fmt.Println(i.String())
		}
	}
	if format.HasErrors(issues) {
		for _, i := range issues {
			if !i.Warning {
				fmt.Fprintln(os.Stderr, i.String())
			}
		}
		fmt.Fprintln(os.Stderr, "firegate: workspace is invalid; run `firegate validate`")
		return 2
	}
	opts := engine.Options{
		EnvName:   *env,
		CLIVars:   varsFlag,
		Seed:      *seed,
		Parallel:  *parallel,
		FailFast:  *failFast,
		SuiteFile: suiteFile,
	}
	if *tags != "" {
		opts.Tags = strings.Split(*tags, ",")
	}
	result, err := engine.Run(ws, opts)
	if err != nil {
		fmt.Fprintln(os.Stderr, "firegate:", err)
		return 2
	}
	formats := strings.Split(*reportFlag, ",")
	for _, f := range formats {
		if strings.TrimSpace(f) == "console" {
			report.Console(os.Stdout, result)
		}
	}
	paths, err := report.WriteReports(result, formats, *reportDir)
	if err != nil {
		fmt.Fprintln(os.Stderr, "firegate:", err)
		return 2
	}
	for _, p := range paths {
		fmt.Println("report:", p)
	}
	if data, err := report.JSON(result); err == nil {
		_ = home.SaveRun(result.ID, data)
	}
	if !result.Passed {
		return 1
	}
	return 0
}

// reorderArgs moves a leading positional path to the end so flags can
// appear after it (firegate run suites/x.yaml --env local).
func reorderArgs(args []string) []string {
	var positional, rest []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if strings.HasPrefix(a, "-") {
			rest = append(rest, a)
			// flag with separate value
			if !strings.Contains(a, "=") && i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") &&
				a != "--fail-fast" && a != "--no-open" && a != "--start" {
				rest = append(rest, args[i+1])
				i++
			}
		} else {
			positional = append(positional, a)
		}
	}
	return append(rest, positional...)
}

func cmdStub(args []string) int {
	fs := flag.NewFlagSet("stub", flag.ContinueOnError)
	port := fs.Int("port", 8080, "port to listen on")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	addr := fmt.Sprintf("127.0.0.1:%d", *port)
	fmt.Printf("FireGate demo stub API on http://%s (Ctrl+C to stop)\n", addr)
	if err := http.ListenAndServe(addr, stubapi.New().Handler()); err != nil {
		fmt.Fprintln(os.Stderr, "firegate stub:", err)
		return 2
	}
	return 0
}

// defaultWorkspace picks the workspace for a bare `firegate` /
// `firegate ui` with no path (the double-clicked-exe case):
//  1. the latest known workspace (~/.firegate/state.json, recorded by
//     ui/run/validate), if it still exists;
//  2. the current directory, if it is inside a workspace;
//  3. ~/.firegate/workspace, created with `init` content on first use,
//     so a first double-click lands somewhere sensible and editable.
func defaultWorkspace() (string, error) {
	if root := home.LastWorkspace(); root != "" {
		return root, nil
	}
	if cwd, err := os.Getwd(); err == nil {
		if root, err := format.FindWorkspaceRoot(cwd); err == nil {
			return root, nil
		}
	}
	d, err := home.Dir()
	if err != nil {
		return "", err
	}
	root := filepath.Join(d, "workspace")
	if !home.IsWorkspace(root) {
		if err := os.MkdirAll(root, 0o755); err != nil {
			return "", err
		}
		if err := format.Init(root, "My"); err != nil {
			return "", err
		}
		fmt.Printf("Created a starter workspace in %s\n", root)
	}
	return root, nil
}

func cmdUI(args []string) int {
	fs := flag.NewFlagSet("ui", flag.ContinueOnError)
	port := fs.Int("port", 0, "port (0 = random)")
	noOpen := fs.Bool("no-open", false, "do not open the browser")
	args = reorderArgs(args)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	var root string
	var err error
	if fs.NArg() > 0 {
		root, _, err = resolveWorkspace(fs.Arg(0))
		if err != nil {
			fmt.Fprintln(os.Stderr, "firegate:", err)
			return 2
		}
	} else {
		root, err = defaultWorkspace()
		if err != nil {
			fmt.Fprintln(os.Stderr, "firegate:", err)
			return 2
		}
	}
	_ = home.RememberWorkspace(root)
	srv := server.New(root, version)
	url, ln, err := srv.Start(*port)
	if err != nil && *port != 0 {
		// Requested port busy (e.g. another FireGate already open):
		// fall back to a free port instead of dying, which matters
		// when the exe was double-clicked with no console to read.
		fmt.Fprintf(os.Stderr, "firegate ui: port %d unavailable (%v), using a free port\n", *port, err)
		url, ln, err = srv.Start(0)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "firegate ui:", err)
		return 2
	}
	defer home.ClearSession()
	// Print the address without the token; the browser gets the real
	// URL and agents read the token from ~/.firegate/session.json.
	display := url
	if i := strings.Index(display, "?token="); i >= 0 {
		display = display[:i]
	}
	fmt.Printf("FireGate UI: %s\nWorkspace: %s\nSession: ~/.firegate/session.json (Ctrl+C to stop)\n", display, root)
	if !*noOpen {
		openBrowser(url)
	}
	_ = ln
	select {} // serve until interrupted
}

func cmdMCP(args []string) int {
	fs := flag.NewFlagSet("mcp", flag.ContinueOnError)
	start := fs.Bool("start", false, "also start the UI/API server")
	workspace := fs.String("workspace", ".", "workspace directory")
	port := fs.Int("port", 0, "UI/API port when --start")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	root, _, err := resolveWorkspace(*workspace)
	if err != nil {
		fmt.Fprintln(os.Stderr, "firegate mcp:", err)
		return 2
	}
	if *start {
		srv := server.New(root, version)
		if _, _, err := srv.Start(*port); err != nil {
			fmt.Fprintln(os.Stderr, "firegate mcp:", err)
			return 2
		}
		defer home.ClearSession()
	}
	mcpServer := &mcp.Server{Root: root, Version: version}
	if err := mcpServer.Serve(os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "firegate mcp:", err)
		return 2
	}
	return 0
}

func cmdImport(args []string) int {
	if len(args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: firegate import postman|openapi|curl <file> [--out DIR] [--name NAME]")
		return 2
	}
	kind, file := args[0], args[1]
	fs := flag.NewFlagSet("import", flag.ContinueOnError)
	out := fs.String("out", ".", "workspace directory to write suites into")
	name := fs.String("name", "", "suite name override")
	if err := fs.Parse(args[2:]); err != nil {
		return 2
	}
	content, err := os.ReadFile(file)
	if err != nil {
		fmt.Fprintln(os.Stderr, "firegate import:", err)
		return 2
	}
	result, err := importer.Import(kind, content, *name)
	if err != nil {
		fmt.Fprintln(os.Stderr, "firegate import:", err)
		return 2
	}
	root, _, err := resolveWorkspace(*out)
	if err != nil {
		root, _ = filepath.Abs(*out)
	}
	for _, f := range result.Files {
		full := filepath.Join(root, f.Path)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			fmt.Fprintln(os.Stderr, "firegate import:", err)
			return 2
		}
		if err := os.WriteFile(full, []byte(f.Content), 0o644); err != nil {
			fmt.Fprintln(os.Stderr, "firegate import:", err)
			return 2
		}
		fmt.Println("created", f.Path)
	}
	for _, skipped := range result.Skipped {
		fmt.Println("skipped:", skipped)
	}
	return 0
}
