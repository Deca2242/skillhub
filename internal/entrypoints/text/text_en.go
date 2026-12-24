package text

import "github.com/Deca2242/skillhub/internal/shared/domain"

func init() {
	bind("CloneUnsupported", &CloneUnsupported, "changes to git clones (apply, disable, remove, enable or undo) are not done on macOS yet; nothing was changed. Reviewing and viewing them does work")
	bind("CloneRemoveUnsupported", &CloneRemoveUnsupported, "on macOS skillhub cannot remove a skill that is a git clone, because it cannot check its special permissions (ACLs); nothing was changed. You can delete the clone's folder by hand")
	bind("V2OperationPending", &V2OperationPending, "a skill management operation is unfinished; run “skillhub recover”")

	bindMap("states", states, map[domain.State]string{
		domain.StateUpToDate:        "up to date",
		domain.StateUpdateAvailable: "update available",
		domain.StateUnchecked:       "not reviewed",
		domain.StateCheckFailed:     "review failed",
		domain.StateNoOrigin:        "no source",
		domain.StateDisabled:        "disabled",
		domain.StateMissing:         "missing",
	})
	bindMap("issues", issues, map[domain.Issue]string{
		domain.IssueLocallyModified:   "modified locally",
		domain.IssueDuplicate:         "duplicate",
		domain.IssueDivergentCopy:     "divergent copy",
		domain.IssueBrokenLink:        "broken link",
		domain.IssueUntrackedBranch:   "branch without tracking",
		domain.IssueInterruptedUpdate: "interrupted update",
		domain.IssueRemovedUpstream:   "removed from the source repository",
	})
	bindMap("labels", labels, map[domain.Label]string{
		domain.LabelNonTextFiles:    "files that are not text",
		domain.LabelTouchesScripts:  "touches scripts",
		domain.LabelModeChange:      "file permission change",
		domain.LabelNewPermissions:  "new permissions",
		domain.LabelSuspiciousText:  "suspicious text",
		domain.LabelLocallyModified: "modified locally",
		domain.LabelTextOnly:        "text only",
	})
	bindMap("candidateStates", candidateStates, map[domain.CandidateState]string{
		domain.CandidatePending:    "pending",
		domain.CandidateApplied:    "applied",
		domain.CandidateSkipped:    "skipped",
		domain.CandidateSuperseded: "superseded",
		domain.CandidateBlocked:    "blocked",
		domain.CandidateFailed:     "failed",
	})
	bindMap("originKinds", originKinds, map[domain.OriginKind]string{
		domain.OriginLock:     "skills lock",
		domain.OriginGitClone: "git clone",
		domain.OriginNone:     "no source",
	})
	bindMap("locationKinds", locationKinds, map[domain.LocationKind]string{
		domain.LocationReal:       "folder",
		domain.LocationSymlink:    "link",
		domain.LocationBrokenLink: "broken link",
	})
	bindMap("operationKinds", operationKinds, map[domain.OperationKind]string{
		domain.OperationApply: "apply",
		domain.OperationUndo:  "undo",
	})
	bindMap("historyActions", historyActions, map[domain.HistoryAction]string{
		domain.ActionApplied:   "applied",
		domain.ActionUndone:    "undone",
		domain.ActionSkipped:   "skipped",
		domain.ActionFailed:    "failed",
		domain.ActionRecovered: "recovered",
	})
	bindMap("snapshotCauses", snapshotCauses, map[domain.SnapshotCause]string{
		domain.SnapshotBeforeApply: "before applying",
		domain.SnapshotBeforeUndo:  "before undoing",
	})
	bindMap("blockReasons", blockReasons, map[domain.BlockReason]string{
		domain.BlockDirtyWorktree:    "the clone has modified or untracked files",
		domain.BlockLocalCommits:     "the clone has its own commits or a divergent history",
		domain.BlockHashMismatch:     "the prepared content does not match the upstream hash",
		domain.BlockUnsupportedEntry: "upstream contains a symbolic link or a submodule",
		domain.BlockLimitsExceeded:   "upstream exceeds the limits of depth, number of files or size",
		domain.BlockGitAttributes:    "the upstream clone brings git attributes that would transform the files when installing them",
	})
	bindMap("fileChangeKinds", fileChangeKinds, map[domain.FileChangeKind]string{
		domain.ChangeAdded:    "added",
		domain.ChangeModified: "modified",
		domain.ChangeRemoved:  "removed",
	})
}
