package text

func init() {
	bindDerived("SimilarUse", &SimilarUse, func() string { return "similar [--json]" })
	bind("SimilarShort", &SimilarShort, "Show the skills whose declared purpose is alike")
	bind("SimilarLong", &SimilarLong, "Shows pairs of global skills whose name and description are about the same thing and that some agent sees at once, with the reason. It is information only: it proposes removing none and changes nothing.\n\nIt comes from rules over the words: it would rather say too little, so there may be pairs it does not detect, above all in different languages. With --json it returns the same data.")
	bind("SimilarNone", &SimilarNone, "No similar skills found.")
}
