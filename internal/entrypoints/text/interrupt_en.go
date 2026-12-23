package text

func init() {
	bind("CLIMsgFinishingChange", &CLIMsgFinishingChange, "finishing the change…")
	bind("CLIMsgCanceled", &CLIMsgCanceled, "interrupted")
	bind("CLIMsgDeadlineExceeded", &CLIMsgDeadlineExceeded, "timed out")
	bind("CLIFmtNotAppliedInterrupted", &CLIFmtNotAppliedInterrupted, "not applied: %s: %s\n")
}
