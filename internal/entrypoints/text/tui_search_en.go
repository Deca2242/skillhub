package text

func init() {
	bind("SearchFieldDescription", &SearchFieldDescription, "description")
	bind("SearchFieldRepo", &SearchFieldRepo, "repository")
	bind("SearchFieldRemote", &SearchFieldRemote, "remote")
}
