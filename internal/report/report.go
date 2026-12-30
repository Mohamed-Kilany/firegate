// Package report renders run results: console, JUnit, HTML, JSON.
package report

import (
	"encoding/json"
	"encoding/xml"
	"fmt"
	"html"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/Mohamed-Kilany/firegate/internal/engine"
)

func Console(w io.Writer, r *engine.RunResult) {
	for _, suite := range r.Suites {
		fmt.Fprintf(w, "\n%s (%s)\n", suite.Name, suite.File)
		for _, sc := range suite.Scenarios {
			for _, st := range sc.Steps {
				mark := "PASS"
				if st.Skipped {
					mark = "SKIP"
				} else if !st.Passed {
					mark = "FAIL"
				}
				fmt.Fprintf(w, "  [%s] %s / %s (%dms)\n", mark, sc.Name, st.Name, st.DurationMs)
				if !st.Passed && !st.Skipped {
					if st.Request != nil {
						fmt.Fprintf(w, "         → %s %s\n", st.Request.Method, st.Request.URL)
					}
					if st.Response != nil {
						fmt.Fprintf(w, "         ← %d %s\n", st.Response.Status, truncate(st.Response.Body, 300))
					}
					if st.Error != "" {
						fmt.Fprintf(w, "         error: %s\n", st.Error)
					}
					for _, a := range st.Assertions {
						if !a.Passed {
							fmt.Fprintf(w, "         ✗ %s: expected %s, actual %s\n", a.Description, a.Expected, a.Actual)
						}
					}
				}
			}
		}
	}
	status := "PASSED"
	if !r.Passed {
		status = "FAILED"
	}
	fmt.Fprintf(w, "\nGate %s: %d passed, %d failed, %d skipped (%d suites, %d scenarios, seed %d, %dms)\n",
		status, r.Summary.Passed, r.Summary.Failed, r.Summary.Skipped, r.Summary.Suites, r.Summary.Scenarios, r.Seed, r.DurationMs)
}

func JSON(r *engine.RunResult) ([]byte, error) {
	return json.MarshalIndent(r, "", "  ")
}

type junitTestSuites struct {
	XMLName  xml.Name     `xml:"testsuites"`
	Tests    int          `xml:"tests,attr"`
	Failures int          `xml:"failures,attr"`
	Skipped  int          `xml:"skipped,attr"`
	Suites   []junitSuite `xml:"testsuite"`
}
type junitSuite struct {
	Name      string      `xml:"name,attr"`
	Tests     int         `xml:"tests,attr"`
	Failures  int         `xml:"failures,attr"`
	Skipped   int         `xml:"skipped,attr"`
	TestCases []junitCase `xml:"testcase"`
}
type junitCase struct {
	Classname string        `xml:"classname,attr"`
	Name      string        `xml:"name,attr"`
	Time      string        `xml:"time,attr"`
	Failure   *junitFailure `xml:"failure,omitempty"`
	Skipped   *struct{}     `xml:"skipped,omitempty"`
}
type junitFailure struct {
	Message string `xml:"message,attr"`
	Body    string `xml:",chardata"`
}

func JUnit(r *engine.RunResult) ([]byte, error) {
	out := junitTestSuites{Tests: r.Summary.Steps, Failures: r.Summary.Failed, Skipped: r.Summary.Skipped}
	for _, suite := range r.Suites {
		js := junitSuite{Name: suite.Name}
		for _, sc := range suite.Scenarios {
			for _, st := range sc.Steps {
				js.Tests++
				tc := junitCase{
					Classname: suite.Name + " / " + sc.Name,
					Name:      st.Name,
					Time:      fmt.Sprintf("%.3f", float64(st.DurationMs)/1000),
				}
				if st.Skipped {
					js.Skipped++
					tc.Skipped = &struct{}{}
				} else if !st.Passed {
					js.Failures++
					var msgs []string
					if st.Error != "" {
						msgs = append(msgs, st.Error)
					}
					for _, a := range st.Assertions {
						if !a.Passed {
							msgs = append(msgs, fmt.Sprintf("%s: expected %s, actual %s", a.Description, a.Expected, a.Actual))
						}
					}
					tc.Failure = &junitFailure{Message: strings.Join(msgs, "; "), Body: strings.Join(msgs, "\n")}
				}
				js.TestCases = append(js.TestCases, tc)
			}
		}
		out.Suites = append(out.Suites, js)
	}
	data, err := xml.MarshalIndent(out, "", "  ")
	if err != nil {
		return nil, err
	}
	return append([]byte(xml.Header), data...), nil
}

func HTML(r *engine.RunResult) []byte {
	var b strings.Builder
	status, color := "PASSED", "#137333"
	if !r.Passed {
		status, color = "FAILED", "#b3261e"
	}
	fmt.Fprintf(&b, `<!DOCTYPE html><html><head><meta charset="utf-8"><title>FireGate report — %s</title>
<style>body{font-family:system-ui,sans-serif;margin:24px;color:#1f2328}h1{font-size:20px}
.badge{display:inline-block;padding:2px 10px;border-radius:10px;color:#fff;background:%s}
table{border-collapse:collapse;width:100%%;margin:12px 0}td,th{border:1px solid #d0d7de;padding:6px 8px;text-align:left;font-size:13px}
.fail{color:#b3261e}.pass{color:#137333}.skip{color:#666}pre{background:#f6f8fa;padding:8px;overflow:auto;font-size:12px}</style></head><body>`,
		html.EscapeString(r.Workspace), color)
	fmt.Fprintf(&b, "<h1>FireGate gate <span class=\"badge\">%s</span></h1><p>%s · env %s · seed %d · %d passed, %d failed, %d skipped · %dms</p>",
		status, html.EscapeString(r.Workspace), html.EscapeString(r.Env), r.Seed,
		r.Summary.Passed, r.Summary.Failed, r.Summary.Skipped, r.DurationMs)
	for _, suite := range r.Suites {
		fmt.Fprintf(&b, "<h2>%s</h2><table><tr><th>Scenario</th><th>Step</th><th>Result</th><th>Detail</th></tr>", html.EscapeString(suite.Name))
		for _, sc := range suite.Scenarios {
			for _, st := range sc.Steps {
				cls, label := "pass", "PASS"
				if st.Skipped {
					cls, label = "skip", "SKIP"
				} else if !st.Passed {
					cls, label = "fail", "FAIL"
				}
				var detail strings.Builder
				if st.Error != "" {
					detail.WriteString(html.EscapeString(st.Error) + "<br>")
				}
				for _, a := range st.Assertions {
					if !a.Passed {
						fmt.Fprintf(&detail, "✗ %s: expected %s, actual %s<br>",
							html.EscapeString(a.Description), html.EscapeString(a.Expected), html.EscapeString(a.Actual))
					}
				}
				fmt.Fprintf(&b, "<tr><td>%s</td><td>%s</td><td class=\"%s\">%s</td><td>%s</td></tr>",
					html.EscapeString(sc.Name), html.EscapeString(st.Name), cls, label, detail.String())
			}
		}
		b.WriteString("</table>")
	}
	b.WriteString("</body></html>")
	return []byte(b.String())
}

// WriteReports writes requested formats into dir; returns file paths.
func WriteReports(r *engine.RunResult, formats []string, dir string) ([]string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	var paths []string
	for _, f := range formats {
		var name string
		var data []byte
		var err error
		switch strings.TrimSpace(f) {
		case "junit":
			name = "firegate-junit.xml"
			data, err = JUnit(r)
		case "html":
			name = "firegate-report.html"
			data = HTML(r)
		case "json":
			name = "firegate-report.json"
			data, err = JSON(r)
		case "console", "":
			continue
		default:
			return paths, fmt.Errorf("unknown report format %q (console|junit|html|json)", f)
		}
		if err != nil {
			return paths, err
		}
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, data, 0o644); err != nil {
			return paths, err
		}
		paths = append(paths, p)
	}
	return paths, nil
}

func truncate(s string, n int) string {
	s = strings.ReplaceAll(s, "\n", " ")
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
