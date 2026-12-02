package text

import (
	"errors"
	"fmt"
	"strings"

	"github.com/Deca2242/skillhub/internal/app"
)

var (
	catalogSearchLabel  = "buscar"
	catalogOriginLabel  = "escribir origen"
	catalogReloadLabel  = "recargar catálogo"
	catalogThemeLabel   = "tema"
	catalogInstallLabel = "instalar"

	TUICatalogPrompt      = "Buscar en skills.sh: "
	TUICatalogSearchKeys  = "enter buscar • esc cancelar"
	catalogBrowseKeys     = "/ " + catalogSearchLabel + " • t " + catalogThemeLabel + " • o " + catalogOriginLabel + " • u " + catalogReloadLabel
	TUICatalogKeys        = catalogBrowseKeys + " • enter " + catalogInstallLabel
	TUIHelpInstallCatalog = "3 Instalar: " + TUICatalogKeys + " • esc cancelar"

	catalogFooterTail       = " • esc cancelar • ? ayuda • q salir"
	TUICatalogFooter        = catalogBrowseKeys + catalogFooterTail
	TUICatalogFooterInstall = TUICatalogKeys + catalogFooterTail

	TUICatalogActionSearch  = "[/] Buscar"
	TUICatalogActionTheme   = "[t] Tema"
	TUICatalogActionOrigin  = "[o] Escribir origen"
	TUICatalogActionReload  = "[u] Recargar catálogo"
	TUICatalogActionInstall = "[enter] Instalar"
	TUICatalogActionBack    = "[esc] Cancelar"

	TUICatalogResults        = "Resultados"
	TUICatalogLoading        = "Consultando skills.sh…"
	TUICatalogEmpty          = "skills.sh no devolvió resultados."
	TUICatalogUnsupported    = "El origen de este resultado no se puede instalar con skillhub."
	TUICatalogInstalled      = catalogInstalled
	TUICatalogNotInstallable = catalogNotSupport
)

// TUICatalogHeading describes the current results, not the draft search.
func TUICatalogHeading(query string, count int) string {
	if query == "" {
		return fmt.Sprintf(tr("Populares en skills.sh (%d)", "Popular on skills.sh (%d)"), count)
	}
	return fmt.Sprintf(tr("Búsqueda «%s» en skills.sh (%d)", "Search «%s» on skills.sh (%d)"), SafeLine(query), count)
}

// TUICatalogThemeHeading describes the Top of a theme.
func TUICatalogThemeHeading(theme string, count int) string {
	return fmt.Sprintf(tr("Top de %s en skills.sh (%d)", "Top %s on skills.sh (%d)"), ThemeLabel(theme), count)
}

// TUICatalogName uses the skill ID if the catalog did not give a name.
func TUICatalogName(e app.CatalogEntry) string {
	if e.Name != "" {
		return SafeLine(e.Name)
	}
	return SafeLine(e.SkillID)
}

// TUICatalogDetails gives the evidence behind the selected row's status.
func TUICatalogDetails(e app.CatalogEntry) []string {
	var lines []string
	switch {
	case e.Installed:
		lines = append(lines, CatalogMark(e))
	case !e.Installable:
		lines = append(lines, TUICatalogUnsupported)
	case e.PossibleDuplicate:
		lines = append(lines, CatalogMark(e))
	}
	if e.Installable && strings.HasPrefix(e.InstallSource, "https://") {
		lines = append(lines, fmt.Sprintf(tr("sitio web %s (no es GitHub)", "website %s (not GitHub)"), SafeLine(e.Source)))
	}
	lines = append(lines, tr("Origen: ", "Source: ")+SafeLine(e.Source), tr("Instalaciones: ", "Installs: ")+Installs(e.Installs))
	if e.Installable {
		lines = append(lines, tr("Para instalar: ", "To install: ")+SafeLine(e.InstallSource))
	}
	return lines
}

// TUICatalogAlreadyInstalled explains the refusal and where to go instead.
func TUICatalogAlreadyInstalled(e app.CatalogEntry) string {
	origin := ""
	if e.InstalledSource != "" {
		origin = tr(" desde ", " from ") + SafeLine(e.InstalledSource)
	}
	return tr("Ya está instalada", "Already installed") + origin + tr(". Ve a Skills (1) o Actualizar (2).", ". Go to Skills (1) or Updates (2).")
}

// TUICatalogError explains a catalog failure without requiring a command.
func TUICatalogError(err error) string {
	if errors.Is(err, app.ErrCatalogCurlMissing) {
		return tr("No se pudo consultar skills.sh en este equipo.", "Could not query skills.sh on this machine.")
	}
	if msg, ok := CatalogError(err); ok {
		return msg
	}
	return tr("No se pudo consultar el catálogo: ", "Could not query the catalog: ") + SafeLine(err.Error())
}
