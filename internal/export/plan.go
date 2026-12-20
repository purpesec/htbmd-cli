package export

import (
	"context"
	"fmt"
	"net/http"

	"github.com/purpesec/htbmd-cli/internal/academy"
)

// Plan keeps access-policy skips separate from resolution failures.
type Plan struct {
	Refs    []academy.ModuleRef
	Skipped int
	Errors  []error
}

func PlanModules(ctx context.Context, public *http.Client, modules []academy.Module) Plan {
	var plan Plan
	for _, mod := range modules {
		if ctx.Err() != nil {
			break
		}
		if academy.HasKnownAccess(mod) && !academy.IsAvailable(mod) {
			plan.Skipped++
			continue
		}
		ref, err := academy.RefFromModuleContext(ctx, public, mod)
		if ctx.Err() != nil {
			break
		}
		if err != nil {
			plan.Errors = append(plan.Errors, fmt.Errorf("resolving %q: %w", mod.Name, err))
			continue
		}
		plan.Refs = append(plan.Refs, ref)
	}
	return plan
}

// PlanPath preserves the requested order and includes IDs not yet in the catalogue.
func PlanPath(path academy.PathSummary, catalogue []academy.Module) Plan {
	byID := make(map[int]academy.Module, len(catalogue))
	for _, m := range catalogue {
		byID[m.ID] = m
	}
	modules := make([]academy.Module, 0, len(path.ModuleIDs))
	for _, id := range path.ModuleIDs {
		if id > 0 {
			mod := byID[id]
			mod.ID = id
			modules = append(modules, mod)
		}
	}
	return PlanModules(context.Background(), nil, modules)
}
