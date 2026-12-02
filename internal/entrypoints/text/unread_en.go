package text

func init() {
	bind("UnreadNote", &UnreadNote,
		"What could be read is shown. Meanwhile, no actions that depend on what could not be read are offered.")
	bind("TUIUnreadNoActions", &TUIUnreadNoActions,
		"No actions are available until everything can be read: see the warning above and check that path.")
}
