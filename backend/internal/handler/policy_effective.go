package handler

import (
	"context"
	"strings"

	"github.com/GeWuYou/mergerail/internal/api/generated"
	"github.com/GeWuYou/mergerail/internal/auth"
	"github.com/GeWuYou/mergerail/internal/domain"
)

// GetRepoEffectivePolicy resolves the 4-layer effective policy and field-level provenance for a
// repository without listing open pull requests. When include_repo_file is false, resolution runs
// strictly against local global + repository override + pool state with zero outbound Forge calls.
func (s *Server) GetRepoEffectivePolicy(
	ctx context.Context,
	request generated.GetRepoEffectivePolicyRequestObject,
) (generated.GetRepoEffectivePolicyResponseObject, error) {
	ctx = requestContext(ctx)
	owner := strings.TrimSpace(request.Owner)
	repoName := strings.TrimSpace(request.Repo)
	if owner == "" || repoName == "" || strings.ContainsAny(owner+repoName, "/ \t\r\n") {
		return generated.GetRepoEffectivePolicy400JSONResponse(buildErrorResponse(ctx, "invalid_request", "valid owner and repo path parameters are required")), nil
	}
	fullName := owner + "/" + repoName
	if _, err := s.authorizeRepo(ctx, auth.CapPoliciesRead, fullName); err != nil {
		if isErr(err, domain.ErrForbidden) {
			return generated.GetRepoEffectivePolicy403JSONResponse(buildErrorResponse(ctx, "forbidden", err.Error())), nil
		}
		return nil, err
	}

	includeRepoFile := true
	if request.Params.IncludeRepoFile != nil {
		includeRepoFile = *request.Params.IncludeRepoFile
	}
	baseBranch := ""
	if request.Params.BaseBranch != nil {
		baseBranch = strings.TrimSpace(*request.Params.BaseBranch)
	}
	if baseBranch == "" {
		baseBranch = "main"
	}

	eff, provenance, repoFilePresent := s.policy.EffectiveWithProvenance(ctx, owner, repoName, baseBranch, includeRepoFile)
	provDTO := make([]generated.PolicyFieldProvenance, 0, len(provenance))
	for _, p := range provenance {
		provDTO = append(provDTO, generated.PolicyFieldProvenance{
			Field:  p.Field,
			Value:  p.Value,
			Source: generated.PolicyFieldProvenanceSource(p.Source),
		})
	}
	poolName := eff.PoolName
	if poolName == "" {
		poolName = "default"
	}
	return generated.GetRepoEffectivePolicy200JSONResponse{
		RepoFullName:    fullName,
		BaseBranch:      baseBranch,
		PoolName:        poolName,
		RepoFilePresent: repoFilePresent,
		EffectivePolicy: toGlobalPolicyDTO(eff.GlobalPolicy),
		Lanes:           toQueueLanesDTO(eff.Lanes),
		Provenance:      provDTO,
	}, nil
}
