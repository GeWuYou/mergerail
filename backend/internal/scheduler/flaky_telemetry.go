package scheduler

import (
	"context"
	"encoding/xml"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/forge"
)

type junitTestSuites struct {
	Suites []junitTestSuite `xml:"testsuite"`
}

type junitTestSuite struct {
	Name      string          `xml:"name,attr"`
	TestCases []junitTestCase `xml:"testcase"`
}

type junitTestCase struct {
	ClassName string          `xml:"classname,attr"`
	Name      string          `xml:"name,attr"`
	Failure   []junitFailNode `xml:"failure"`
	Error     []junitFailNode `xml:"error"`
}

type junitFailNode struct {
	Message string `xml:"message,attr"`
	Body    string `xml:",chardata"`
}

// ParseJUnitFailedTests extracts unique sorted failed test-case names from JUnit XML documents
// (supporting both <testsuites> and standalone <testsuite> root elements).
func ParseJUnitFailedTests(raw string) []string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || !strings.Contains(trimmed, "<testcase") {
		return nil
	}
	var suites []junitTestSuite
	var root junitTestSuites
	if err := xml.Unmarshal([]byte(trimmed), &root); err == nil && len(root.Suites) > 0 {
		suites = root.Suites
	} else {
		var single junitTestSuite
		if err := xml.Unmarshal([]byte(trimmed), &single); err == nil && len(single.TestCases) > 0 {
			suites = []junitTestSuite{single}
		}
	}
	seen := make(map[string]struct{})
	for _, s := range suites {
		for _, tc := range s.TestCases {
			if len(tc.Failure) == 0 && len(tc.Error) == 0 {
				continue
			}
			name := formatJUnitTestName(tc.ClassName, tc.Name)
			if name != "" {
				seen[name] = struct{}{}
			}
		}
	}
	return sortedSetKeys(seen)
}

func formatJUnitTestName(className, testName string) string {
	cn := strings.TrimSpace(className)
	tn := strings.TrimSpace(testName)
	if cn != "" && tn != "" {
		return cn + "." + tn
	}
	if tn != "" {
		return tn
	}
	return cn
}

var (
	goFailTestRe     = regexp.MustCompile(`(?m)^--- FAIL:\s+([A-Za-z0-9_./-]+)`)
	pytestFailTestRe = regexp.MustCompile(`(?m)^FAILED\s+([^\s]+::[^\s]+)`)
	rustFailTestRe   = regexp.MustCompile(`(?m)^test\s+([A-Za-z0-9_:.-]+)\s+\.\.\.\s+FAILED\b`)
	jestFailTestRe   = regexp.MustCompile(`(?m)^\s*[✕×✗]\s+([^\n(]{2,120})`)
)

// ExtractFailedTestsFromLog extracts test-case identifiers from Go, pytest, Rust, Jest/Vitest logs,
// or embedded JUnit XML fragments.
func ExtractFailedTestsFromLog(logText string) []string {
	if strings.TrimSpace(logText) == "" {
		return nil
	}
	seen := make(map[string]struct{})
	for _, name := range ParseJUnitFailedTests(logText) {
		seen[name] = struct{}{}
	}
	for _, re := range []*regexp.Regexp{goFailTestRe, pytestFailTestRe, rustFailTestRe, jestFailTestRe} {
		for _, m := range re.FindAllStringSubmatch(logText, -1) {
			if len(m) >= 2 {
				if name := strings.TrimSpace(m[1]); name != "" {
					seen[name] = struct{}{}
				}
			}
		}
	}
	return sortedSetKeys(seen)
}

// ExtractFailedTestsFromAnnotations extracts test names from GitHub Check Run failure annotations.
func ExtractFailedTestsFromAnnotations(anns []forge.CheckRunAnnotation) map[string][]string {
	byCheck := make(map[string]map[string]struct{})
	add := func(checkName, testName string) {
		cn := strings.TrimSpace(checkName)
		tn := strings.TrimSpace(testName)
		if cn == "" || tn == "" {
			return
		}
		if byCheck[cn] == nil {
			byCheck[cn] = make(map[string]struct{})
		}
		byCheck[cn][tn] = struct{}{}
	}
	for _, a := range anns {
		if strings.EqualFold(a.Level, "notice") {
			continue
		}
		extracted := ExtractFailedTestsFromLog(a.Message)
		if len(extracted) > 0 {
			for _, tn := range extracted {
				add(a.CheckName, tn)
			}
			continue
		}
		title := strings.TrimSpace(a.Title)
		if title != "" && len(title) <= 160 {
			add(a.CheckName, title)
		} else if p := strings.TrimSpace(a.Path); p != "" {
			add(a.CheckName, p)
		}
	}
	out := make(map[string][]string, len(byCheck))
	for k, set := range byCheck {
		out[k] = sortedSetKeys(set)
	}
	return out
}

func sortedSetKeys(m map[string]struct{}) []string {
	if len(m) == 0 {
		return nil
	}
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// recordCIRunTelemetry persists job and test-level outcomes for denominator-accurate flaky rate analytics.
func (e *Engine) recordCIRunTelemetry(
	ctx context.Context,
	owner, repo, headSHA string,
	runID int64,
	outcome string,
	jobs []forge.ActionJob,
	failedSummaries []domain.FailedJobSummary,
	now time.Time,
) {
	if e.store == nil {
		return
	}
	fullName := owner + "/" + repo
	annByCheck := e.collectCheckRunFailedTests(ctx, owner, repo, headSHA, outcome)
	logByJob := indexFailedJobLogs(failedSummaries)
	entries := buildCIRunTelemetryEntries(fullName, headSHA, runID, outcome, jobs, annByCheck, logByJob, now)
	if len(entries) > 0 {
		_ = e.store.RecordCIRunTelemetry(ctx, entries)
	}
}

func (e *Engine) collectCheckRunFailedTests(ctx context.Context, owner, repo, headSHA, outcome string) map[string][]string {
	if outcome == "passed" {
		return nil
	}
	inspector, ok := e.forge.(forge.CheckRunAnnotationsInspector)
	if !ok {
		return nil
	}
	anns, err := inspector.ListCheckRunAnnotations(ctx, owner, repo, headSHA)
	if err != nil || len(anns) == 0 {
		return nil
	}
	return ExtractFailedTestsFromAnnotations(anns)
}

func indexFailedJobLogs(failedSummaries []domain.FailedJobSummary) map[string]string {
	logByJob := make(map[string]string, len(failedSummaries))
	for _, s := range failedSummaries {
		if s.Name != "" && s.LogTail != "" {
			logByJob[strings.ToLower(strings.TrimSpace(s.Name))] = s.LogTail
		}
	}
	return logByJob
}

func resolveTelemetryJobOutcome(outcome, conclusion string) string {
	if outcome != "completed" {
		return outcome
	}
	switch strings.ToLower(strings.TrimSpace(conclusion)) {
	case "success", "skipped", "neutral":
		return "passed"
	default:
		return "failed"
	}
}

func buildCIRunTelemetryEntries(
	fullName, headSHA string,
	runID int64,
	outcome string,
	jobs []forge.ActionJob,
	annByCheck map[string][]string,
	logByJob map[string]string,
	now time.Time,
) []domain.CIRunTelemetry {
	entries := make([]domain.CIRunTelemetry, 0, len(jobs))
	for _, j := range jobs {
		jobName := strings.TrimSpace(j.Name)
		if jobName == "" {
			continue
		}
		jobOutcome := resolveTelemetryJobOutcome(outcome, j.Conclusion)
		tests := append([]string(nil), annByCheck[jobName]...)
		if tail := logByJob[strings.ToLower(jobName)]; tail != "" {
			tests = append(tests, ExtractFailedTestsFromLog(tail)...)
		}
		if len(tests) == 0 {
			entries = append(entries, domain.CIRunTelemetry{
				RepoFullName: fullName,
				JobName:      jobName,
				HeadSHA:      headSHA,
				RunID:        runID,
				Outcome:      jobOutcome,
				ObservedAt:   now,
			})
			continue
		}
		entries = appendUniqueTestTelemetry(entries, fullName, jobName, headSHA, runID, jobOutcome, tests, now)
	}
	return entries
}

func appendUniqueTestTelemetry(
	entries []domain.CIRunTelemetry,
	fullName, jobName, headSHA string,
	runID int64,
	jobOutcome string,
	tests []string,
	now time.Time,
) []domain.CIRunTelemetry {
	seen := make(map[string]struct{}, len(tests))
	for _, tName := range tests {
		if _, dup := seen[tName]; dup {
			continue
		}
		seen[tName] = struct{}{}
		entries = append(entries, domain.CIRunTelemetry{
			RepoFullName: fullName,
			JobName:      jobName,
			TestName:     tName,
			HeadSHA:      headSHA,
			RunID:        runID,
			Outcome:      jobOutcome,
			ObservedAt:   now,
		})
	}
	return entries
}

type requiredStatusEval struct {
	matched []forge.CommitStatus
	missing []string
	pending []string
	passURL string
	failed  *CheckEvaluation
}

func evalRequiredStatusContexts(
	requiredContexts []string,
	statusByCtx map[string]forge.CommitStatus,
	eff domain.EffectivePolicy,
	now time.Time,
) requiredStatusEval {
	res := requiredStatusEval{
		matched: make([]forge.CommitStatus, 0, len(requiredContexts)),
	}
	for _, reqCtx := range requiredContexts {
		st, ok := findStatus(statusByCtx, reqCtx)
		if !ok {
			if !isQuarantinedCheck(eff, reqCtx, "", now) {
				res.missing = append(res.missing, reqCtx)
			}
			continue
		}
		if isQuarantinedCheck(eff, reqCtx, st.Context, now) {
			continue
		}
		res.matched = append(res.matched, st)
		if isFailureStatus(st.Status) {
			ev := CheckEvaluation{
				Outcome:    ChecksFailed,
				Summary:    fmt.Sprintf("Required check %q failed (%s)", reqCtx, st.Status),
				SummaryKey: "ci.required_check_failed",
				SummaryParams: map[string]string{
					"check":  reqCtx,
					"status": st.Status,
				},
				URL: st.TargetURL,
			}
			res.failed = &ev
			return res
		}
		if res.passURL == "" {
			res.passURL = st.TargetURL
		}
		if !strings.EqualFold(st.Status, "success") {
			res.pending = append(res.pending, fmt.Sprintf("%s=%s", reqCtx, st.Status))
		}
	}
	return res
}

func findRunningActionRun(reqRuns []forge.ActionRun) (CheckEvaluation, bool) {
	for _, r := range reqRuns {
		if r.Status == "queued" || r.Status == "in_progress" || r.Status == "waiting" {
			return CheckEvaluation{
				Outcome:    ChecksPending,
				Summary:    fmt.Sprintf("Actions run #%d still %s", r.RunNumber, r.Status),
				SummaryKey: "ci.actions_run_still",
				SummaryParams: map[string]string{
					"run":    strconv.FormatInt(r.RunNumber, 10),
					"status": r.Status,
				},
				URL:   r.HTMLURL,
				RunID: r.ID,
			}, true
		}
	}
	return CheckEvaluation{}, false
}

func isQuarantinedCheck(eff domain.EffectivePolicy, checkName, statusContext string, now time.Time) bool {
	if len(eff.QuarantinedChecks) == 0 {
		return false
	}
	return eff.IsCheckQuarantined(checkName, now) || (statusContext != "" && eff.IsCheckQuarantined(statusContext, now))
}

func isQuarantinedActionRun(eff domain.EffectivePolicy, r forge.ActionRun, now time.Time) bool {
	if len(eff.QuarantinedChecks) == 0 {
		return false
	}
	if r.Path != "" && eff.IsCheckQuarantined(r.Path, now) {
		return true
	}
	wf := workflowKey(r)
	return wf != "" && eff.IsCheckQuarantined(wf, now)
}

func (e *Engine) recordPassedRunTelemetry(
	ctx context.Context,
	owner, repo, headSHA string,
	prNumber int,
	verifiedOnly bool,
	now time.Time,
) {
	if e.store == nil || strings.TrimSpace(headSHA) == "" {
		return
	}
	runs, err := listActionRunsCached(ctx, e.forge, owner, repo, 30)
	if err != nil || len(runs) == 0 {
		return
	}
	matched := matchCandidateRuns(runs, prNumber, headSHA, verifiedOnly)
	for _, r := range matched {
		if r.ID <= 0 || !strings.EqualFold(r.Status, "completed") {
			continue
		}
		jobs, jErr := e.forge.ListActionRunJobs(ctx, owner, repo, r.ID)
		if jErr != nil || len(jobs) == 0 {
			continue
		}
		e.recordCIRunTelemetry(ctx, owner, repo, headSHA, r.ID, "completed", jobs, nil, now)
	}
}

func isFailureStatus(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "failure", "error":
		return true
	default:
		return false
	}
}

func isFailedConclusion(c string) bool {
	switch strings.ToLower(strings.TrimSpace(c)) {
	case "failure", "timed_out", "cancelled", "action_required":
		return true
	default:
		return false
	}
}
