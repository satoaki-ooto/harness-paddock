package paddock

import (
	"errors"
	"fmt"
	"strings"
)

var (
	ErrInvalidPlacement        = errors.New("invalid placement")
	errPlacementNotImplemented = errors.New("placement mode not implemented")
)

type placementMode string

const (
	placementWorktree    placementMode = "worktree"
	placementCurrentPane placementMode = "current-pane"
	placementNewTab      placementMode = "new-tab"
	placementExistingTab placementMode = "existing-tab"
)

type placementPlan struct {
	mode      placementMode
	direction string // current-pane / existing-tab: "right"|"down" (default "right"); others: ""
	tab       string // existing-tab only; exact value (NOT trimmed)
	tabLabel  string // new-tab only; "" means omitted
}

func resolvePlacement(req SpawnRequest) (placementPlan, error) {
	if err := validatePlacementValues(req); err != nil {
		return placementPlan{}, err
	}
	if err := validateBranchExclusivity(req); err != nil {
		return placementPlan{}, err
	}
	if err := validatePlacementConflicts(req); err != nil {
		return placementPlan{}, err
	}
	return newPlacementPlan(req), nil
}

func validatePlacementValues(req SpawnRequest) error {
	if req.Target != nil && *req.Target != "pane" && *req.Target != "tab" {
		return fmt.Errorf("%w: --target must be \"pane\" or \"tab\", got %q", ErrInvalidPlacement, *req.Target)
	}
	if req.Direction != nil && *req.Direction != "right" && *req.Direction != "down" {
		return fmt.Errorf("%w: --direction must be \"right\" or \"down\", got %q", ErrInvalidPlacement, *req.Direction)
	}
	if req.Tab != nil && strings.TrimSpace(*req.Tab) == "" {
		return fmt.Errorf("%w: --tab must not be empty", ErrInvalidPlacement)
	}
	if req.TabLabel != nil && strings.TrimSpace(*req.TabLabel) == "" {
		return fmt.Errorf("%w: --tab-label must not be empty", ErrInvalidPlacement)
	}
	return nil
}

func validateBranchExclusivity(req SpawnRequest) error {
	if req.Branch == "" {
		return nil
	}
	if req.Target != nil {
		return fmt.Errorf("%w: --branch cannot be combined with --target", ErrInvalidPlacement)
	}
	if req.Tab != nil {
		return fmt.Errorf("%w: --branch cannot be combined with --tab", ErrInvalidPlacement)
	}
	if req.TabLabel != nil {
		return fmt.Errorf("%w: --branch cannot be combined with --tab-label", ErrInvalidPlacement)
	}
	if req.Direction != nil {
		return fmt.Errorf("%w: --branch cannot be combined with --direction", ErrInvalidPlacement)
	}
	return nil
}

func validatePlacementConflicts(req SpawnRequest) error {
	targetIsTab := req.Target != nil && *req.Target == "tab"
	if targetIsTab && req.Tab != nil {
		return fmt.Errorf("%w: --target tab cannot be combined with --tab", ErrInvalidPlacement)
	}
	if targetIsTab && req.Direction != nil {
		return fmt.Errorf("%w: --target tab cannot be combined with --direction", ErrInvalidPlacement)
	}
	if req.TabLabel != nil && (req.Target == nil || *req.Target == "pane") {
		return fmt.Errorf("%w: --tab-label requires --target tab", ErrInvalidPlacement)
	}
	return nil
}

func newPlacementPlan(req SpawnRequest) placementPlan {
	direction := "right"
	if req.Direction != nil {
		direction = *req.Direction
	}
	switch {
	case req.Branch != "":
		return placementPlan{mode: placementWorktree}
	case req.Target != nil && *req.Target == "tab":
		plan := placementPlan{mode: placementNewTab}
		if req.TabLabel != nil {
			plan.tabLabel = *req.TabLabel
		}
		return plan
	case req.Tab != nil:
		return placementPlan{mode: placementExistingTab, direction: direction, tab: *req.Tab}
	default:
		return placementPlan{mode: placementCurrentPane, direction: direction}
	}
}

// plannedTargetCommands renders the offline command(s) that obtain the target
// pane for the placement mode. Live-only IDs stay as fixed placeholders so
// --dry-run never touches HERDR_ENV or a live snapshot.
func plannedTargetCommands(req SpawnRequest, plan placementPlan) [][]string {
	switch plan.mode {
	case placementWorktree:
		wtArgs := []string{"wt", "switch"}
		if req.Create {
			wtArgs = append(wtArgs, "--create")
		}
		wtArgs = append(wtArgs, req.Branch, "--no-cd", "--format=json")
		return [][]string{
			wtArgs,
			{"herdr", "worktree", "open", "--path", "<wt_path>", "--label", req.Branch, "--no-focus", "--json"},
		}
	case placementCurrentPane:
		return [][]string{{"herdr", "pane", "split", "--current", "--direction", plan.direction, "--cwd", req.CWD, "--no-focus"}}
	case placementNewTab:
		cmd := []string{"herdr", "tab", "create", "--workspace", "<workspace_id>", "--cwd", req.CWD}
		if plan.tabLabel != "" {
			cmd = append(cmd, "--label", plan.tabLabel)
		}
		return [][]string{append(cmd, "--no-focus")}
	case placementExistingTab:
		return [][]string{{"herdr", "pane", "split", "--pane", "<tab_pane_id>", "--direction", plan.direction, "--cwd", req.CWD, "--no-focus"}}
	default:
		return nil
	}
}
