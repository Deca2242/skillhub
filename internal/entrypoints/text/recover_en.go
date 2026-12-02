package text

func init() {
	bind("RecoverNoOp", &RecoverNoOp, "There is no interrupted operation.\n")
	bind("RecoverPending", &RecoverPending, "The update is still pending and you can approve it again.\n")
	bind("RecoverAlsoCleared", &RecoverAlsoCleared, "The copy of an unfinished install was also removed.\n")

	bind("fmtRecovered", &fmtRecovered, "Recovered %s: the previous version was restored from snapshot %s.\n")
	bind("fmtRecoveredEmpty", &fmtRecoveredEmpty, "The operation on %s never changed anything; its leftovers were discarded.\n")
	bind("fmtRecoverLeft", &fmtRecoverLeft, "There was no interrupted operation; incomplete leftovers were removed: %s.\n")
	bind("fmtRecoverNote", &fmtRecoverNote, "Note: %s\n")
	bind("msgLeftSnapshot", &msgLeftSnapshot, "1 incomplete snapshot")
	bind("fmtLeftSnapshots", &fmtLeftSnapshots, "%d incomplete snapshots")
	bind("msgLeftStaging", &msgLeftStaging, "the copy of an unfinished install")

	bindMap("recoverNotes", recoverNotes, map[string]string{
		"lock entry removed by another tool; not recreated":  "another tool removed the lock entry; it was not created again",
		"lock entry ref changed by another tool; left as is": "another tool changed the ref of the lock entry; it was left as it was",
		"lock entry rewritten by another tool; left as is":   "another tool rewrote the lock entry; it was left as it was",
	})
}
