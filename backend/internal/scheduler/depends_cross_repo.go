package scheduler

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/forge"
)

var crossRepoRefRe = regexp.MustCompile(`([A-Za-z0-9_.-]+(?:/[A-Za-z0-9_.-]+)+)#(\d+)\b`)

func collectCrossRepoLineRefs(line, currentRepo string, selfPR int, seen map[string]domain.CrossRepoDependency) {
	trimmedCurrent := strings.TrimSpace(currentRepo)
	for _, sub := range crossRepoRefRe.FindAllStringSubmatch(line, -1) {
		if len(sub) < 3 {
			continue
		}
		targetRepo := strings.Trim(strings.TrimSpace(sub[1]), "/")
		targetPR, err := strconv.Atoi(sub[2])
		if err != nil || targetPR <= 0 || targetRepo == "" {
			continue
		}
		if strings.EqualFold(targetRepo, trimmedCurrent) && targetPR == selfPR {
			continue
		}
		key := strings.ToLower(targetRepo) + "#" + strconv.Itoa(targetPR)
		seen[key] = domain.CrossRepoDependency{
			RepoFullName:       trimmedCurrent,
			PRNumber:           selfPR,
			TargetRepoFullName: targetRepo,
			TargetPRNumber:     targetPR,
		}
	}
}

// ParseCrossRepoDependsOn extracts unique, sorted cross-repository pull request references
// ("Depends-On: owner/repo#123" or GitLab nested "group/sub/repo#123"), ignoring fenced code blocks.
func ParseCrossRepoDependsOn(body, currentRepo string, selfPR int) []domain.CrossRepoDependency {
	if body == "" {
		return nil
	}
	cleaned := stripMarkdownFencedCodeBlocks(body)
	seen := make(map[string]domain.CrossRepoDependency)
	for _, m := range dependsLineRe.FindAllStringSubmatch(cleaned, -1) {
		if len(m) >= 2 {
			collectCrossRepoLineRefs(m[1], currentRepo, selfPR, seen)
		}
	}
	if len(seen) == 0 {
		return nil
	}
	out := make([]domain.CrossRepoDependency, 0, len(seen))
	for _, d := range seen {
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool {
		if !strings.EqualFold(out[i].TargetRepoFullName, out[j].TargetRepoFullName) {
			return strings.ToLower(out[i].TargetRepoFullName) < strings.ToLower(out[j].TargetRepoFullName)
		}
		return out[i].TargetPRNumber < out[j].TargetPRNumber
	})
	return out
}

func depNodeKey(repo string, pr int) string {
	return strings.ToLower(strings.TrimSpace(repo)) + "#" + strconv.Itoa(pr)
}

// DetectCrossRepoDependencyCycles detects dependency cycles across both local and cross-repo
// Depends-On edges in the store, returning a map of lower(repo)#pr -> human-readable cycle reason.
func DetectCrossRepoDependencyCycles(
	allCrossDeps []domain.CrossRepoDependency,
	openItems []domain.QueueItem,
) map[string]string {
	adj := make(map[string][]string)
	display := make(map[string]string)
	addEdge := func(fromRepo string, fromPR int, toRepo string, toPR int) {
		fk := depNodeKey(fromRepo, fromPR)
		tk := depNodeKey(toRepo, toPR)
		display[fk] = fmt.Sprintf("%s#%d", fromRepo, fromPR)
		display[tk] = fmt.Sprintf("%s#%d", toRepo, toPR)
		adj[fk] = append(adj[fk], tk)
	}
	for _, it := range openItems {
		for _, localDep := range it.DependsOn {
			addEdge(it.RepoFullName, it.PRNumber, it.RepoFullName, localDep)
		}
	}
	for _, d := range allCrossDeps {
		addEdge(d.RepoFullName, d.PRNumber, d.TargetRepoFullName, d.TargetPRNumber)
	}
	nodes := make([]string, 0, len(adj))
	for k := range adj {
		sort.Strings(adj[k])
		nodes = append(nodes, k)
	}
	sort.Strings(nodes)

	reasons := make(map[string]string)
	for _, start := range nodes {
		if cycle := findCrossRepoCycleFrom(start, adj); len(cycle) > 0 {
			parts := make([]string, len(cycle))
			for i, node := range cycle {
				if lbl := display[node]; lbl != "" {
					parts[i] = lbl
				} else {
					parts[i] = node
				}
			}
			reasons[start] = fmt.Sprintf("Cross-repo Depends-On cycle detected (%s)", strings.Join(parts, " -> "))
		}
	}
	return reasons
}

func findCrossRepoCycleFrom(start string, adj map[string][]string) []string {
	var path []string
	inPath := make(map[string]int)
	visited := make(map[string]bool)

	var dfs func(cur string) []string
	dfs = func(cur string) []string {
		neighbors := adj[cur]
		if len(neighbors) == 0 {
			return nil
		}
		inPath[cur] = len(path)
		path = append(path, cur)
		for _, nxt := range neighbors {
			if idx, cyc := inPath[nxt]; cyc {
				out := append([]string(nil), path[idx:]...)
				out = append(out, nxt)
				return out
			}
			if visited[nxt] {
				continue
			}
			if found := dfs(nxt); len(found) > 0 {
				return found
			}
		}
		delete(inPath, cur)
		path = path[:len(path)-1]
		visited[cur] = true
		return nil
	}
	return dfs(start)
}

func (e *Engine) persistCrossRepoDependencies(
	ctx context.Context,
	fullName string,
	prByNum map[int]forge.PullRequest,
	itemByPR map[int]domain.QueueItem,
) map[int][]domain.CrossRepoDependency {
	depsByPR := make(map[int][]domain.CrossRepoDependency)
	for prNum, pr := range prByNum {
		if _, tracked := itemByPR[prNum]; !tracked {
			continue
		}
		cdeps := ParseCrossRepoDependsOn(pr.Body, fullName, prNum)
		if err := e.store.ReplaceCrossRepoDependencies(ctx, fullName, prNum, cdeps); err != nil {
			e.logger.Warn("persist cross-repo dependencies failed", "repo", fullName, "pr", prNum, "error", err)
		}
		if len(cdeps) > 0 {
			depsByPR[prNum] = cdeps
		}
	}
	return depsByPR
}

func (e *Engine) applyCrossRepoDepState(
	ctx context.Context,
	owner, repo string,
	eff domain.EffectivePolicy,
	prNum int,
	deps []domain.CrossRepoDependency,
	prByNum map[int]forge.PullRequest,
	itemByPR map[int]domain.QueueItem,
	cycleReasons map[string]string,
) {
	it, ok := itemByPR[prNum]
	if !ok || (it.State != domain.StateWaitingDep && it.State != domain.StateQueued) {
		return
	}
	if reason, inCycle := cycleReasons[depNodeKey(owner+"/"+repo, prNum)]; inCycle {
		e.eject(ctx, owner, repo, eff, it, domain.EjectOther, reason, "")
		delete(itemByPR, prNum)
		return
	}
	status, reason := e.evaluateCrossRepoDeps(ctx, deps)
	switch status {
	case depDeadlocked:
		e.eject(ctx, owner, repo, eff, it, domain.EjectOther, reason, "")
		delete(itemByPR, prNum)
	case depWaiting:
		if it.State == domain.StateQueued {
			e.transitionLocalized(ctx, &it, domain.StateWaitingDep, domain.QueueEventDependenciesChanged,
				"Waiting on cross-repo Depends-On pull requests", "event_msg.dependencies_changed", nil)
			itemByPR[prNum] = it
		}
	case depAllMerged:
		if it.State == domain.StateWaitingDep {
			localStatus, _ := e.evaluateDependencies(ctx, owner, repo, it.DependsOn, prByNum)
			if localStatus == depAllMerged {
				clearItemLastError(&it)
				e.transitionLocalized(ctx, &it, domain.StateQueued, domain.QueueEventDependenciesSatisfied,
					"All Depends-On pull requests merged", "event_msg.dependencies_satisfied", nil)
				itemByPR[prNum] = it
			}
		}
	}
}

func (e *Engine) reconcileCrossRepoDependencies(
	ctx context.Context,
	owner, repo string,
	eff domain.EffectivePolicy,
	prByNum map[int]forge.PullRequest,
	itemByPR map[int]domain.QueueItem,
) {
	fullName := owner + "/" + repo
	depsByPR := e.persistCrossRepoDependencies(ctx, fullName, prByNum, itemByPR)
	if len(depsByPR) == 0 {
		return
	}

	allCrossDeps, err := e.store.ListAllCrossRepoDependencies(ctx)
	if err != nil {
		e.logger.Warn("list all cross-repo dependencies failed", "repo", fullName, "error", err)
		return
	}
	allOpenItems, _ := e.store.ListOpenQueueItems(ctx)
	cycleReasons := DetectCrossRepoDependencyCycles(allCrossDeps, allOpenItems)

	prNums := make([]int, 0, len(depsByPR))
	for prNum := range depsByPR {
		prNums = append(prNums, prNum)
	}
	sort.Ints(prNums)

	for _, prNum := range prNums {
		e.applyCrossRepoDepState(ctx, owner, repo, eff, prNum, depsByPR[prNum], prByNum, itemByPR, cycleReasons)
	}
}

func (e *Engine) evaluateCrossRepoDeps(ctx context.Context, deps []domain.CrossRepoDependency) (depEvalStatus, string) {
	if len(deps) == 0 {
		return depAllMerged, ""
	}
	hasPending := false
	for _, d := range deps {
		targetOwner, targetRepo, ok := forge.SplitRepoPath(d.TargetRepoFullName)
		if !ok {
			return depDeadlocked, fmt.Sprintf("Invalid cross-repo Depends-On reference %s#%d", d.TargetRepoFullName, d.TargetPRNumber)
		}
		pr, err := e.forge.GetPull(ctx, targetOwner, targetRepo, d.TargetPRNumber)
		if errors.Is(err, domain.ErrNotFound) {
			return depDeadlocked, fmt.Sprintf("Depends-On PR %s#%d was not found", d.TargetRepoFullName, d.TargetPRNumber)
		}
		if err != nil {
			hasPending = true
			continue
		}
		if pr.Merged {
			continue
		}
		if strings.EqualFold(pr.State, "closed") {
			return depDeadlocked, fmt.Sprintf("Depends-On PR %s#%d was closed without being merged", d.TargetRepoFullName, d.TargetPRNumber)
		}
		hasPending = true
	}
	if hasPending {
		return depWaiting, ""
	}
	return depAllMerged, ""
}
