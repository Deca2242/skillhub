package text

func init() {
	bind("SearchUse", &SearchUse, "search <query> [--limit n] [--json] [--refresh]")
	bind("SearchShort", &SearchShort, "Search the skills.sh catalog for skills")
	bind("SearchLong", &SearchLong,
		"Searches the public skills.sh catalog and shows each skill's name, its source and\n"+
			"how many times it was installed. It only reads: it installs nothing.\n\n"+
			"To install a result use “skillhub skills install <source>”, which shows the\n"+
			"review and the plan before applying: owner/repo@skill for GitHub, or https://site@skill\n"+
			"for a website that publishes its skills at /.well-known/agent-skills/ (it is marked as\n"+
			"“website (not GitHub)”). A result that installation does not support is marked as not\n"+
			"installable.\n\n"+
			"Each search is kept in the cache for an hour; --refresh queries again. If\n"+
			"skills.sh does not respond and a saved search exists, it is shown with a warning. The query\n"+
			"uses curl; the SKILLS_API_URL variable changes the catalog address.")
	bind("PopularUse", &PopularUse, "popular [--theme theme] [--limit n] [--json] [--refresh]")
	bind("PopularShort", &PopularShort, "List the most installed skills on skills.sh, by theme")
	bind("PopularLong", &PopularLong,
		"Lists the most installed skills on skills.sh. skills.sh does not publish its ranking without a\n"+
			"credential, so the list is built from the fixed searches of each theme, one after\n"+
			"another, without repeats and sorted by installs. It is not a global skills.sh ranking.\n"+
			"With --theme only the skills of that theme are shown; without it, those of all themes.\n"+
			"“Other” has no popular skills. It only reads: it installs nothing.\n\n"+
			"To install a result use “skillhub skills install <source>”: owner/repo@skill for\n"+
			"GitHub, or https://site@skill for a website.\n"+
			"Searches are kept in the cache for an hour; --refresh queries again.")
	bind("FlagPopularTheme", &FlagPopularTheme, "theme of the popular skills (id from the theme list; “Other” has no popular skills)")
	bind("FlagCatalogLimit", &FlagCatalogLimit, "maximum number of results (between 1 and 100)")
	bind("FlagRefresh", &FlagRefresh, "query skills.sh even if the cache is still valid")

	bind("CatalogNoResults", &CatalogNoResults, "skills.sh returned no results for “%s”.\n")
	bind("CatalogNoPopular", &CatalogNoPopular, "skills.sh returned no results.\n")
	bind("CatalogThemeNoTop", &CatalogThemeNoTop, "the theme “%s” has no popular skills; the themes with popular skills are: %s")
	bind("CatalogLimitRange", &CatalogLimitRange, "--limit must be between 1 and 100 (got %d)")
	bind("CatalogCacheNotSaved", &CatalogCacheNotSaved, "Warning: could not save the catalog cache: %v\n")

	bind("catalogHeader", &catalogHeader, "NAME\tSOURCE\tINSTALLS\tSTATUS\n")
	bind("catalogInstalled", &catalogInstalled, "installed")
	bind("catalogInstalledOrigin", &catalogInstalledOrigin, "installed (%s)")
	bind("catalogDuplicateOrigin", &catalogDuplicateOrigin, "possible duplicate (%s, of %s)")
	bind("catalogDuplicateNoOrigin", &catalogDuplicateNoOrigin, "possible duplicate (%s, no source)")
	bind("catalogWebsite", &catalogWebsite, "website (not GitHub)")
	bind("catalogNotSupport", &catalogNotSupport, "unsupported")
	bind("catalogInstallHelp", &catalogInstallHelp, "To install: skillhub skills install <source>, with owner/repo@skill for GitHub or https://site@skill for a website\n")
	bind("catalogStale", &catalogStale, "Warning: %s. Showing saved results from %s.\n")
}
