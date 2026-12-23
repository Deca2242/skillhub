package text

import (
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/shared/domain"
	"github.com/Deca2242/skillhub/internal/updates"
)

// Texts of the updates of website skills (docs/design-v4.md section 2). A
// website publishes no commits, so every place that shows one names the site.

// WebHost is the host of a website skill's address, without www.
func WebHost(address string) string {
	u, err := url.Parse(address)
	if err != nil || u.Host == "" {
		return address
	}
	return strings.TrimPrefix(u.Host, "www.")
}

// WebSiteName is what stands where a commit would, "" host when unknown.
func WebSiteName(host string) string {
	if host == "" {
		return tr("sitio web", "website")
	}
	return fmt.Sprintf(tr("sitio web %s", "website %s"), SafeLine(host))
}

// WebNoCommits says what approving an update of a website skill means.
func WebNoCommits() string {
	return tr("El sitio no publica commits: apruebas exactamente el contenido que se muestra.",
		"The website publishes no commits: you approve exactly the content shown.")
}

// WebShowHeader is the header of updates show for a website skill; from is
// the tree of the installed folder.
func WebShowHeader(target, id, from, host, to, state, labels string) string {
	return fmt.Sprintf(tr("Skill:      %s\nCandidato:  %s\nDe:         árbol %s\nA:          %s, árbol %s\nEstado:     %s\nEtiquetas:  %s\n",
		"Skill:      %s\nCandidate:  %s\nFrom:       tree %s\nTo:         %s, tree %s\nState:      %s\nLabels:     %s\n"),
		target, id, from, WebSiteName(host), to, state, labels)
}

// WebShowLocal is the notice of a website skill with the user's changes.
func WebShowLocal() string {
	return tr("Esta skill tiene cambios tuyos: aplicar la reemplaza por lo que publica hoy el sitio web. Tus cambios se conservan en un snapshot.\nSolo se muestra el diff de la carpeta instalada a lo que publica el sitio.\n",
		"This skill has changes of yours: applying replaces it with what the website publishes today. Your changes are kept in a snapshot.\nOnly the diff from the installed folder to what the website publishes is shown.\n")
}

// WebInstalledSection heads the diff of an edited website skill.
func WebInstalledSection() string {
	return tr("instalada → sitio web", "installed → website")
}

// WebPlanRow is a row of the apply plan for a website skill.
func WebPlanRow(target, id, host, tree, labels string) string {
	return fmt.Sprintf(tr("  %s\tcandidato %s\t%s (árbol %s)\tetiquetas: %s\n", "  %s\tcandidate %s\t%s (tree %s)\tlabels: %s\n"),
		target, id, WebSiteName(host), tree, labels)
}

// WebSkipPlan and WebSkipped are updates skip for a website skill.
func WebSkipPlan(host, target string) string {
	return fmt.Sprintf(tr("Se omitiría lo que publica hoy el %s para %s.\n", "What the %s publishes today for %s would be skipped.\n"),
		WebSiteName(host), target)
}

// WebSkipped confirms a skip of a website skill.
func WebSkipped(host, target string) string {
	return fmt.Sprintf(tr("Omitido lo que publica hoy el %s para %s: no se mostrará hasta que el sitio publique otro contenido.\n",
		"Skipped what the %s publishes today for %s: it will not be shown until the website publishes other content.\n"),
		WebSiteName(host), target)
}

// WebRemovedUpstream says that the site no longer lists a skill.
func WebRemovedUpstream() string {
	return tr("el sitio web ya no publica esta skill", "the website no longer publishes this skill")
}

// WebUncheckable says why a website skill cannot be checked; err is what the
// check reported, nil when there is no website reader.
func WebUncheckable(err error) string {
	switch {
	case errors.Is(err, updates.ErrNoWebDigest):
		return WebUncheckedReason(app.UncheckedNoWebDigest)
	case errors.Is(err, updates.ErrNoWebSite):
		return WebUncheckedReason(app.UncheckedNoWebSite)
	}
	return WebUncheckedReason(app.UncheckedWebSource)
}

// WebUncheckedReason is the plain-words reason of an unchecked website skill.
func WebUncheckedReason(r app.UncheckedReason) string {
	switch r {
	case app.UncheckedNoWebDigest:
		return tr("no se puede revisar: el lock no guarda una huella válida de lo instalado; eliminarla y volver a instalarla lo resuelve",
			"cannot be checked: the lock keeps no valid fingerprint of what was installed; removing and installing it again fixes it")
	case app.UncheckedNoWebSite:
		return tr("no se puede revisar: el lock no guarda la dirección del sitio web; eliminarla y volver a instalarla lo resuelve",
			"cannot be checked: the lock keeps no website address; removing and installing it again fixes it")
	default:
		return tr("no se puede revisar: no hay un lector de sitios web",
			"cannot be checked: there is no website reader")
	}
}

// WebCheckError words the failure of a website check. An error it does not
// recognize gets a general text, never the raw English one.
func WebCheckError(err error) string {
	switch app.WebCheckProblem(err) {
	case app.ErrSiteUnavailable:
		return tr("no se pudo leer el sitio web: revisa tu conexión y vuelve a revisar",
			"the website could not be read: check your connection and check again")
	case app.ErrNoWellKnown:
		return tr("el sitio web ya no publica su lista de skills en la dirección desde la que se instaló",
			"the website no longer publishes its list of skills at the address it was installed from")
	case app.ErrWebTooLarge:
		return tr("lo que publica el sitio web supera los límites de descarga (cantidad de archivos o tamaño)",
			"what the website publishes exceeds the download limits (number of files or size)")
	case app.ErrWebDigestMismatch:
		return tr("lo descargado no coincide con lo que anuncia el sitio web: puede estar a medio publicarse o alterado",
			"what was downloaded does not match what the website announces: it may be half published or altered")
	case app.ErrWebArchive:
		return tr("el sitio web entrega la skill comprimida, y skillhub todavía no la lee así",
			"the website delivers the skill compressed, and skillhub does not read it that way yet")
	case app.ErrUnsafeWebFile:
		return tr("el sitio web nombra un archivo de otro lugar o con una ruta peligrosa, así que no se descarga",
			"the website names a file from elsewhere or with an unsafe path, so it is not downloaded")
	}
	return tr("no se pudo revisar lo que publica el sitio web; vuelve a intentarlo",
		"what the website publishes could not be checked; try again")
}

// WebTUIShow is the line of the TUI diff from the installed tree to the site.
func WebTUIShow(from, host, to string) string {
	return fmt.Sprintf(tr("De árbol %s al %s (árbol %s)\n", "From tree %s to the %s (tree %s)\n"), from, WebSiteName(host), to)
}

// WebTUITree is the detail line of the apply confirmation.
func WebTUITree(tree, host string) string {
	return fmt.Sprintf(tr("Árbol:     %s (%s)\n", "Tree:      %s (%s)\n"), tree, WebSiteName(host))
}

// WebTUIVersions tells, in the panel, where an update comes from.
func WebTUIVersions(host string) string {
	return fmt.Sprintf(tr("Lo que publica hoy el %s.", "What the %s publishes today."), WebSiteName(host))
}

// WebTUIModified replaces the warnings that speak of the author's version.
func WebTUIModified() string {
	return tr("Esta skill tiene cambios tuyos: aplicar los reemplaza\ncon lo que publica hoy el sitio web (se guarda una copia permanente).\nSe muestra el diff de la carpeta instalada a la del sitio.",
		"This skill has changes of yours: applying replaces them\nwith what the website publishes today (a permanent copy is kept).\nThe diff from the installed folder to the website's is shown.")
}

// WebUpdateSummary is TUIUpdateSummary for a website skill.
func WebUpdateSummary(name string, files int, locallyModified bool) Summary {
	s := TUIUpdateSummary(name, files, locallyModified)
	s.Lines[0] = fmt.Sprintf(tr("Se instala lo que publica hoy el sitio web (%d archivo(s) cambian).", "What the website publishes today is installed (%d file(s) change)."), files)
	s.Lines = append(s.Lines, WebNoCommits())
	return s
}

// WebPlainProblems is TUIPlainProblems for a website skill, which has no
// source repository.
func WebPlainProblems(state domain.State, issues []domain.Issue) []string {
	out := TUIPlainProblems(state, issues)
	for i := range out {
		if out[i] == plainIssues[domain.IssueRemovedUpstream] {
			out[i] = tr("El sitio web ya no publica esta skill.", "The website no longer publishes this skill.")
		}
	}
	return out
}

// WebGuideUpdate is TUIGuideUpdate for a website skill.
func WebGuideUpdate() string {
	return tr("El sitio web publica otro contenido.", "The website publishes other content.")
}

// TUIViewLabel heads the diff shown by a review.
func TUIViewLabel() string { return tr("Vista", "View") }

// WebDetailSite is the origin line of a website skill's detail.
func WebDetailSite(host string) string {
	return fmt.Sprintf(tr("  Sitio web (no es GitHub): %s\n", "  Website (not GitHub): %s\n"), SafeLine(host))
}
