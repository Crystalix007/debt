package report

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"html"
	"strings"

	"github.com/Crystalix007/debt/internal/history"
	"github.com/Crystalix007/debt/internal/model"
)

//go:embed assets/history-viewer.css
var historyViewerCSS string

//go:embed assets/history-viewer.js
var historyViewerJS string

// HTMLHistoryOptions selects the initial view of the interactive history
// viewer. Both fields are optional.
type HTMLHistoryOptions struct {
	Axis   string // optional initial single axis ID; empty selects all axes
	Metric string // optional initial metric (density, mass or systemic)
}

// Validate checks HTML viewer options before an expensive history sweep.
func (o HTMLHistoryOptions) Validate() error {
	return validateAxisMetric(o.Axis, o.Metric)
}

// HTMLHistory renders a history document as a self-contained, offline HTML
// viewer. The canonical history document is embedded as JSON, and all CSS and
// JavaScript are inlined: the file opens directly in a browser with no server,
// no CDN and no network access. Output is deterministic for the same document.
func HTMLHistory(d history.Document, opts HTMLHistoryOptions) ([]byte, error) {
	if err := opts.Validate(); err != nil {
		return nil, err
	}
	history.SortDocument(&d)
	// json.Marshal escapes <, > and & as \u003c, \u003e and \u0026, so commit
	// subjects containing "</script>" cannot break out of the data element.
	data, err := json.Marshal(d)
	if err != nil {
		return nil, err
	}

	metric := opts.Metric
	if metric == "" {
		metric = history.MetricDensity
	}

	var b strings.Builder
	b.WriteString("<!DOCTYPE html>\n<html lang=\"en\">\n<head>\n<meta charset=\"utf-8\">\n")
	b.WriteString("<meta name=\"viewport\" content=\"width=device-width, initial-scale=1\">\n")
	b.WriteString("<title>debt history viewer</title>\n<style>\n")
	b.WriteString(historyViewerCSS)
	b.WriteString("</style>\n</head>\n")
	fmt.Fprintf(&b, "<body data-axes=\"%s\" data-initial-axis=\"%s\" data-initial-metric=\"%s\" data-initial-x=\"commit_index\">\n",
		html.EscapeString(strings.Join(model.Axes, ",")),
		html.EscapeString(opts.Axis),
		html.EscapeString(metric),
	)

	b.WriteString("<header>\n<h1>debt history viewer</h1>\n")
	fmt.Fprintf(&b, "<p class=\"meta\">schema <code>%s</code> · tool <code>%s</code> · config <code>%s</code></p>\n",
		html.EscapeString(d.SchemaVersion), html.EscapeString(d.ToolVersion), html.EscapeString(d.ConfigHash))
	fmt.Fprintf(&b, "<p class=\"meta\">from <code>%s</code> to <code>%s</code> · total commits <code>%d</code> · sampled <code>%d</code> · stride <code>%d</code> · full history <code>%s</code></p>\n",
		html.EscapeString(d.Range.FromCommit), html.EscapeString(d.Range.ToCommit),
		d.Range.TotalCommits, d.Range.SampledCommits, d.Range.Stride, html.EscapeString(boolStr(d.Range.FullHistory)))
	b.WriteString("</header>\n")
	b.WriteString("<noscript><p class=\"error\">This viewer needs JavaScript to draw the chart. The underlying data is embedded as JSON in this file.</p></noscript>\n")

	b.WriteString("<main class=\"layout\">\n<section id=\"controls\" aria-label=\"View controls\">\n")
	b.WriteString("<fieldset><legend>Axes</legend>\n<div id=\"axis-controls\">\n")
	for _, axis := range model.Axes {
		checked := ""
		if opts.Axis == "" || opts.Axis == axis {
			checked = " checked"
		}
		fmt.Fprintf(&b, "<label><input type=\"checkbox\" name=\"axis\" value=\"%s\"%s> <span>%s</span></label>\n",
			html.EscapeString(axis), checked, html.EscapeString(axis))
	}
	b.WriteString("</div>\n</fieldset>\n")
	b.WriteString("<label>Metric\n<select id=\"metric-select\">\n")
	for _, m := range []string{history.MetricDensity, history.MetricMass, history.MetricSystemic} {
		selected := ""
		if m == metric {
			selected = " selected"
		}
		fmt.Fprintf(&b, "<option value=\"%s\"%s>%s</option>\n", m, selected, m)
	}
	b.WriteString("</select>\n</label>\n")
	b.WriteString("<label>X axis\n<select id=\"x-select\">\n")
	b.WriteString("<option value=\"commit_index\" selected>commit_index (burst-aware)</option>\n")
	b.WriteString("<option value=\"author_date\">author_date</option>\n")
	b.WriteString("</select>\n</label>\n")
	b.WriteString("<div class=\"buttons\">\n")
	b.WriteString("<button type=\"button\" id=\"reset-zoom\">Reset zoom</button>\n")
	b.WriteString("<button type=\"button\" id=\"reset-view\">Reset view</button>\n")
	b.WriteString("<button type=\"button\" id=\"download-csv\">Download view CSV</button>\n")
	b.WriteString("</div>\n<p class=\"hint\">Drag on the chart to zoom. Unknown values are gaps, never zero. Everything runs locally from the embedded data; no network access is used.</p>\n")
	b.WriteString("</section>\n")

	b.WriteString("<section id=\"viz\" aria-label=\"History chart and summary\">\n")
	b.WriteString("<div id=\"chart-wrap\">\n")
	b.WriteString("<svg id=\"chart\" role=\"img\" aria-label=\"Debt history chart\" viewBox=\"0 0 960 420\" preserveAspectRatio=\"xMidYMid meet\"></svg>\n")
	b.WriteString("<div id=\"tooltip\" hidden></div>\n")
	b.WriteString("</div>\n")
	b.WriteString("<div id=\"legend\" aria-label=\"Legend\"></div>\n")

	b.WriteString("<h2>Trend summary</h2>\n")
	b.WriteString("<table id=\"trend-table\">\n<thead><tr><th>axis</th><th>status</th><th>points</th><th>total</th><th>slope</th><th>slope CI</th><th>median delta</th><th>note</th></tr></thead>\n")
	b.WriteString("<tbody id=\"trend-body\"></tbody>\n</table>\n")

	b.WriteString("<h2>Events in view</h2>\n")
	b.WriteString("<p class=\"hint\" id=\"event-note\"></p>\n")
	b.WriteString("<ul id=\"event-list\"></ul>\n")
	b.WriteString("</section>\n</main>\n")

	b.WriteString("<script id=\"debt-history-data\" type=\"application/json\">")
	b.Write(data)
	b.WriteString("</script>\n<script>\n")
	b.WriteString(historyViewerJS)
	b.WriteString("</script>\n</body>\n</html>\n")
	return []byte(b.String()), nil
}
