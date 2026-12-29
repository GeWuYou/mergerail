package handler

import (
	"github.com/GeWuYou/mergerail/internal/api/generated"
	"github.com/GeWuYou/mergerail/internal/domain"
)

func applyWave3ToGlobalPolicyDTO(dto *generated.GlobalPolicy, p domain.GlobalPolicy) {
	preChecks := nonNilStringSlice(p.PreEnqueueRequiredChecks)
	queueChecks := nonNilStringSlice(p.QueueRequiredChecks)
	redMainWFs := nonNilStringSlice(p.RedMainWorkflows)
	teams := cloneStringSliceMapOrEmpty(p.CodeownersTeamMembers)
	ctxName := p.EffectivePRCommitStatusContext()
	dto.PrCommitStatusEnabled = boolPtr(p.PRCommitStatusEnabled)
	dto.PrCommitStatusContext = &ctxName
	dto.PreEnqueueRequiredChecks = &preChecks
	dto.QueueRequiredChecks = &queueChecks
	dto.RequireCodeownersApproval = boolPtr(p.RequireCodeownersApproval)
	dto.DismissStaleApprovalsOnHeadChange = boolPtr(p.DismissStaleApprovalsOnHeadChange)
	dto.CodeownersTeamMembers = &teams
	dto.AutoPauseOnRedMain = boolPtr(p.AutoPauseOnRedMain)
	dto.AutoResumeOnGreenMain = boolPtr(p.AutoResumeOnGreenMain)
	dto.RedMainWorkflows = &redMainWFs
	dto.PriorityAgingSecPerPoint = intPtr(p.PriorityAgingSecPerPoint)
	dto.MaxPreemptionsPerPr = intPtr(p.MaxPreemptionsPerPR)
}

func applyWave3FromGlobalPolicyDTO(p *domain.GlobalPolicy, dto generated.GlobalPolicy) {
	p.PRCommitStatusEnabled = derefBool(dto.PrCommitStatusEnabled, false)
	if dto.PrCommitStatusContext != nil {
		p.PRCommitStatusContext = *dto.PrCommitStatusContext
	} else {
		p.PRCommitStatusContext = domain.DefaultPRCommitStatusContext
	}
	if dto.PreEnqueueRequiredChecks != nil {
		p.PreEnqueueRequiredChecks = append([]string(nil), (*dto.PreEnqueueRequiredChecks)...)
	}
	if dto.QueueRequiredChecks != nil {
		p.QueueRequiredChecks = append([]string(nil), (*dto.QueueRequiredChecks)...)
	}
	p.RequireCodeownersApproval = derefBool(dto.RequireCodeownersApproval, false)
	p.DismissStaleApprovalsOnHeadChange = derefBool(dto.DismissStaleApprovalsOnHeadChange, false)
	if dto.CodeownersTeamMembers != nil {
		p.CodeownersTeamMembers = cloneStringSliceMapOrEmpty(*dto.CodeownersTeamMembers)
	} else {
		p.CodeownersTeamMembers = map[string][]string{}
	}
	p.AutoPauseOnRedMain = derefBool(dto.AutoPauseOnRedMain, false)
	p.AutoResumeOnGreenMain = derefBool(dto.AutoResumeOnGreenMain, false)
	if dto.RedMainWorkflows != nil {
		p.RedMainWorkflows = append([]string(nil), (*dto.RedMainWorkflows)...)
	}
	p.PriorityAgingSecPerPoint = derefInt(dto.PriorityAgingSecPerPoint, 0)
	p.MaxPreemptionsPerPR = derefInt(dto.MaxPreemptionsPerPr, 0)
}

func applyWave3ToRepoOverrideDTO(dto *generated.RepoOverride, ov domain.RepoOverride) {
	if ov.RedMainPaused {
		dto.RedMainPaused = boolPtr(true)
	}
	dto.PrCommitStatusEnabled = ov.PRCommitStatusEnabled
	dto.PrCommitStatusContext = strPtrOrNil(ov.PRCommitStatusContext)
	if len(ov.PreEnqueueRequiredChecks) > 0 {
		cp := append([]string(nil), ov.PreEnqueueRequiredChecks...)
		dto.PreEnqueueRequiredChecks = &cp
	}
	if len(ov.QueueRequiredChecks) > 0 {
		cp := append([]string(nil), ov.QueueRequiredChecks...)
		dto.QueueRequiredChecks = &cp
	}
	dto.RequireCodeownersApproval = ov.RequireCodeownersApproval
	dto.DismissStaleApprovalsOnHeadChange = ov.DismissStaleApprovalsOnHeadChange
	if len(ov.CodeownersTeamMembers) > 0 {
		cp := cloneStringSliceMapOrEmpty(ov.CodeownersTeamMembers)
		dto.CodeownersTeamMembers = &cp
	}
	dto.AutoPauseOnRedMain = ov.AutoPauseOnRedMain
	dto.AutoResumeOnGreenMain = ov.AutoResumeOnGreenMain
	if len(ov.RedMainWorkflows) > 0 {
		cp := append([]string(nil), ov.RedMainWorkflows...)
		dto.RedMainWorkflows = &cp
	}
	dto.PriorityAgingSecPerPoint = ov.PriorityAgingSecPerPoint
	dto.MaxPreemptionsPerPr = ov.MaxPreemptionsPerPR
}

func applyWave3FromRepoOverrideDTO(ov *domain.RepoOverride, dto generated.RepoOverride) {
	ov.PRCommitStatusEnabled = dto.PrCommitStatusEnabled
	if dto.PrCommitStatusContext != nil {
		ov.PRCommitStatusContext = *dto.PrCommitStatusContext
	}
	if dto.PreEnqueueRequiredChecks != nil {
		ov.PreEnqueueRequiredChecks = append([]string(nil), (*dto.PreEnqueueRequiredChecks)...)
	}
	if dto.QueueRequiredChecks != nil {
		ov.QueueRequiredChecks = append([]string(nil), (*dto.QueueRequiredChecks)...)
	}
	ov.RequireCodeownersApproval = dto.RequireCodeownersApproval
	ov.DismissStaleApprovalsOnHeadChange = dto.DismissStaleApprovalsOnHeadChange
	if dto.CodeownersTeamMembers != nil {
		ov.CodeownersTeamMembers = cloneStringSliceMapOrEmpty(*dto.CodeownersTeamMembers)
	}
	ov.AutoPauseOnRedMain = dto.AutoPauseOnRedMain
	ov.AutoResumeOnGreenMain = dto.AutoResumeOnGreenMain
	if dto.RedMainWorkflows != nil {
		ov.RedMainWorkflows = append([]string(nil), (*dto.RedMainWorkflows)...)
	}
	ov.PriorityAgingSecPerPoint = dto.PriorityAgingSecPerPoint
	ov.MaxPreemptionsPerPR = dto.MaxPreemptionsPerPr
}

func cloneStringSliceMapOrEmpty(in map[string][]string) map[string][]string {
	out := make(map[string][]string, len(in))
	for k, v := range in {
		cp := append([]string(nil), v...)
		if cp == nil {
			cp = []string{}
		}
		out[k] = cp
	}
	return out
}
