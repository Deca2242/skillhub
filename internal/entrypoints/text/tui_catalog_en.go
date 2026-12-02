package text

func init() {
	bind("catalogSearchLabel", &catalogSearchLabel, "search")
	bind("catalogOriginLabel", &catalogOriginLabel, "enter source")
	bind("catalogReloadLabel", &catalogReloadLabel, "reload catalog")
	bind("catalogThemeLabel", &catalogThemeLabel, "theme")
	bind("catalogInstallLabel", &catalogInstallLabel, "install")

	bind("TUICatalogPrompt", &TUICatalogPrompt, "Search skills.sh: ")
	bind("TUICatalogSearchKeys", &TUICatalogSearchKeys, "enter search • esc cancel")
	bindDerived("catalogBrowseKeys", &catalogBrowseKeys, func() string {
		return "/ " + catalogSearchLabel + " • t " + catalogThemeLabel + " • o " + catalogOriginLabel + " • u " + catalogReloadLabel
	})
	bindDerived("TUICatalogKeys", &TUICatalogKeys, func() string {
		return catalogBrowseKeys + " • enter " + catalogInstallLabel
	})
	bindDerived("TUIHelpInstallCatalog", &TUIHelpInstallCatalog, func() string {
		return tr("3 Instalar: ", "3 Install: ") + TUICatalogKeys + tr(" • esc cancelar", " • esc cancel")
	})

	bind("catalogFooterTail", &catalogFooterTail, " • esc cancel • ? help • q quit")
	bindDerived("TUICatalogFooter", &TUICatalogFooter, func() string {
		return catalogBrowseKeys + catalogFooterTail
	})
	bindDerived("TUICatalogFooterInstall", &TUICatalogFooterInstall, func() string {
		return TUICatalogKeys + catalogFooterTail
	})

	bind("TUICatalogActionSearch", &TUICatalogActionSearch, "[/] Search")
	bind("TUICatalogActionTheme", &TUICatalogActionTheme, "[t] Theme")
	bind("TUICatalogActionOrigin", &TUICatalogActionOrigin, "[o] Enter source")
	bind("TUICatalogActionReload", &TUICatalogActionReload, "[u] Reload catalog")
	bind("TUICatalogActionInstall", &TUICatalogActionInstall, "[enter] Install")
	bind("TUICatalogActionBack", &TUICatalogActionBack, "[esc] Cancel")

	bind("TUICatalogResults", &TUICatalogResults, "Results")
	bind("TUICatalogLoading", &TUICatalogLoading, "Querying skills.sh…")
	bind("TUICatalogEmpty", &TUICatalogEmpty, "skills.sh returned no results.")
	bind("TUICatalogUnsupported", &TUICatalogUnsupported,
		"The source of this result cannot be installed with skillhub.")
	// These two follow the texts of catalog.go, which bind their own English.
	bindDerived("TUICatalogInstalled", &TUICatalogInstalled, func() string { return catalogInstalled })
	bindDerived("TUICatalogNotInstallable", &TUICatalogNotInstallable, func() string { return catalogNotSupport })
}
