(function () {
  "use strict";

  var dataEl = document.getElementById("debt-history-data");
  if (!dataEl) return;

  var doc;
  try {
    doc = JSON.parse(dataEl.textContent || "{}");
  } catch (err) {
    showError("Embedded history data could not be parsed: " + err.message);
    return;
  }

  var body = document.body;
  var AXES = splitList(body.dataset.axes);
  var METRICS = ["density", "mass", "systemic"];
  var COLORS = {
    comprehension: "#1f77b4",
    coupling: "#ff7f0e",
    accretion: "#2ca02c",
    fragility: "#d62728",
    correctness: "#9467bd",
    malleability: "#8c564b",
    performance: "#e377c2",
    operations: "#7f7f7f"
  };
  var FALLBACK_COLORS = ["#4c78a8", "#f58518", "#54a24b", "#e45756", "#72b7b2", "#b279a2", "#eeca3b", "#9d755d"];
  var SVG_NS = "http://www.w3.org/2000/svg";
  var W = 960, H = 420;
  var MARGIN = { top: 36, right: 24, bottom: 52, left: 68 };

  var points = Array.isArray(doc.points) ? doc.points : [];
  var trends = Array.isArray(doc.trends) ? doc.trends : [];
  var events = Array.isArray(doc.events) ? doc.events : [];

  var initialAxis = body.dataset.initialAxis || "";
  var initialState = {
    metric: METRICS.indexOf(body.dataset.initialMetric) >= 0 ? body.dataset.initialMetric : "density",
    xMode: body.dataset.initialX === "author_date" ? "author_date" : "commit_index",
    axes: initialAxis ? [initialAxis] : AXES.slice(),
    xMin: null,
    xMax: null
  };

  var metricSelect = document.getElementById("metric-select");
  var xSelect = document.getElementById("x-select");
  var axisControls = document.getElementById("axis-controls");
  var resetZoomBtn = document.getElementById("reset-zoom");
  var resetViewBtn = document.getElementById("reset-view");
  var downloadBtn = document.getElementById("download-csv");
  var svg = document.getElementById("chart");
  var tooltip = document.getElementById("tooltip");
  var legend = document.getElementById("legend");
  var trendBody = document.getElementById("trend-body");
  var eventList = document.getElementById("event-list");
  var eventNote = document.getElementById("event-note");
  var chartWrap = document.getElementById("chart-wrap");

  if (!svg || !metricSelect || !xSelect || !axisControls || !trendBody || !legend) {
    return;
  }

  function showError(message) {
    var host = document.getElementById("viz") || document.body;
    var div = document.createElement("div");
    div.className = "error";
    div.textContent = message;
    host.insertBefore(div, host.firstChild);
  }

  function splitList(v) {
    return (v || "").split(",").map(function (s) { return s.trim(); }).filter(Boolean);
  }

  function isNum(v) {
    return typeof v === "number" && isFinite(v);
  }

  function axisPoints(p) {
    return p && Array.isArray(p.axes) ? p.axes : [];
  }

  function axisPoint(p, axis) {
    var list = axisPoints(p);
    for (var i = 0; i < list.length; i++) {
      if (list[i] && list[i].axis === axis) return list[i];
    }
    return null;
  }

  function metricValue(a, metric) {
    if (!a) return null;
    var v = a[metric];
    return isNum(v) ? v : null;
  }

  function pointIndex(p, fallback) {
    return isNum(p && p.index) ? p.index : fallback;
  }

  function commitIndexOf(p, fallback) {
    if (isNum(p && p.commit_index)) return p.commit_index;
    return fallback;
  }

  function xValue(p, fallback) {
    if (initialState.xMode === "author_date") {
      var ms = Date.parse(p && p.author_date ? p.author_date : "");
      return isFinite(ms) ? ms : null;
    }
    return commitIndexOf(p, fallback);
  }

  function axisColor(axis) {
    if (COLORS[axis]) return COLORS[axis];
    var idx = AXES.indexOf(axis);
    return FALLBACK_COLORS[(idx >= 0 ? idx : 0) % FALLBACK_COLORS.length];
  }

  function formatNum(v) {
    if (!isNum(v)) return "unknown";
    if (v === 0) return "0";
    var abs = Math.abs(v);
    if (abs >= 1000) return v.toFixed(0);
    if (abs >= 10) return trimNum(v.toFixed(2));
    if (abs >= 0.01) return trimNum(v.toFixed(4));
    return v.toPrecision(4);
  }

  function trimNum(s) {
    return s.indexOf(".") >= 0 ? s.replace(/0+$/, "").replace(/\.$/, "") : s;
  }

  function formatX(v) {
    if (!isNum(v)) return "unknown";
    if (initialState.xMode === "author_date") {
      var d = new Date(v);
      return isFinite(d.getTime()) ? d.toISOString().slice(0, 10) : "unknown";
    }
    return String(Math.round(v));
  }

  function selectedAxes() {
    return initialState.axes.filter(function (axis) { return AXES.indexOf(axis) >= 0; });
  }

  function readAxisChecks() {
    var checked = [];
    var boxes = axisControls.querySelectorAll("input[type=checkbox][name=axis]");
    for (var i = 0; i < boxes.length; i++) {
      if (boxes[i].checked) checked.push(boxes[i].value);
    }
    return AXES.filter(function (axis) { return checked.indexOf(axis) >= 0; });
  }

  function fullDomain() {
    var vals = [];
    for (var i = 0; i < points.length; i++) {
      var xv = xValue(points[i], i);
      if (isNum(xv)) vals.push(xv);
    }
    if (!vals.length) return null;
    var min = Math.min.apply(null, vals);
    var max = Math.max.apply(null, vals);
    if (min === max) {
      if (initialState.xMode === "author_date") {
        min = min - 86400000;
        max = max + 86400000;
      } else {
        min = min - 0.5;
        max = max + 0.5;
      }
    }
    return [min, max];
  }

  function currentDomain() {
    var full = fullDomain();
    if (!full) return null;
    var lo = full[0], hi = full[1];
    if (isNum(initialState.xMin) && isNum(initialState.xMax) && initialState.xMax > initialState.xMin) {
      lo = Math.max(lo, initialState.xMin);
      hi = Math.min(hi, initialState.xMax);
      if (hi <= lo) return full;
    }
    return [lo, hi];
  }

  function svgEl(name, attrs) {
    var el = document.createElementNS(SVG_NS, name);
    if (attrs) {
      for (var key in attrs) {
        if (Object.prototype.hasOwnProperty.call(attrs, key)) {
          el.setAttribute(key, String(attrs[key]));
        }
      }
    }
    return el;
  }

  function addText(parent, attrs, text) {
    var el = svgEl("text", attrs);
    el.textContent = text;
    parent.appendChild(el);
    return el;
  }

  function clearChildren(el) {
    while (el && el.firstChild) el.removeChild(el.firstChild);
  }

  function ticks(min, max, count) {
    var out = [];
    if (!isNum(min) || !isNum(max) || !(max > min)) return out;
    for (var i = 0; i <= count; i++) {
      out.push(min + (max - min) * (i / count));
    }
    return out;
  }

  function viewEvents(domain) {
    if (!domain) return [];
    var axes = selectedAxes();
    var out = [];
    for (var i = 0; i < events.length; i++) {
      var e = events[i];
      if (!e || e.metric !== initialState.metric) continue;
      if (axes.indexOf(e.axis) < 0) continue;
      var xv = eventX(e);
      if (!isNum(xv) || xv < domain[0] || xv > domain[1]) continue;
      out.push(e);
    }
    return out;
  }

  function eventX(e) {
    var idx = isNum(e.index) ? e.index : -1;
    var p = null;
    for (var i = 0; i < points.length; i++) {
      if (pointIndex(points[i], i) === idx) { p = points[i]; break; }
    }
    if (!p) return null;
    return xValue(p, idx);
  }

  function render() {
    if (!svg) return;
    clearChildren(svg);
    renderLegend();
    renderTrends();

    var domain = currentDomain();
    if (!domain) {
      addText(svg, { x: W / 2, y: H / 2, "class": "empty-note" }, "No sampled points to display.");
      clearChildren(tooltip);
      renderEventsList([]);
      return;
    }

    var axes = selectedAxes();
    var innerW = W - MARGIN.left - MARGIN.right;
    var innerH = H - MARGIN.top - MARGIN.bottom;

    var visible = [];
    for (var i = 0; i < points.length; i++) {
      var xv = xValue(points[i], i);
      if (!isNum(xv) || xv < domain[0] || xv > domain[1]) continue;
      visible.push({ p: points[i], x: xv, i: i });
    }

    var yVals = [];
    for (var vi = 0; vi < visible.length; vi++) {
      for (var ai = 0; ai < axes.length; ai++) {
        var a = axisPoint(visible[vi].p, axes[ai]);
        var mv = metricValue(a, initialState.metric);
        if (mv !== null) yVals.push(mv);
      }
    }

    var yMin, yMax;
    if (yVals.length) {
      yMin = Math.min.apply(null, yVals);
      yMax = Math.max.apply(null, yVals);
      if (yMin === yMax) {
        var pad = Math.abs(yMin) > 0 ? Math.abs(yMin) * 0.1 : 0.5;
        yMin -= pad;
        yMax += pad;
      } else {
        var span = yMax - yMin;
        yMin -= span * 0.06;
        yMax += span * 0.06;
      }
    } else {
      yMin = 0;
      yMax = 1;
    }

    function xScale(v) { return MARGIN.left + ((v - domain[0]) / (domain[1] - domain[0])) * innerW; }
    function yScale(v) { return MARGIN.top + (1 - ((v - yMin) / (yMax - yMin))) * innerH; }

    // Grid and y-axis labels.
    var yTicks = ticks(yMin, yMax, 5);
    for (var yt = 0; yt < yTicks.length; yt++) {
      var yy = yScale(yTicks[yt]);
      svg.appendChild(svgEl("line", {
        x1: MARGIN.left, y1: yy, x2: MARGIN.left + innerW, y2: yy, "class": "grid-line"
      }));
      addText(svg, {
        x: MARGIN.left - 8, y: yy + 4, "class": "tick-label", "text-anchor": "end"
      }, formatNum(yTicks[yt]));
    }

    // X ticks.
    var xTicks = ticks(domain[0], domain[1], 6);
    for (var xt = 0; xt < xTicks.length; xt++) {
      var xx = xScale(xTicks[xt]);
      svg.appendChild(svgEl("line", {
        x1: xx, y1: MARGIN.top, x2: xx, y2: MARGIN.top + innerH, "class": "grid-line"
      }));
      addText(svg, {
        x: xx, y: H - MARGIN.bottom + 20, "class": "tick-label", "text-anchor": "middle"
      }, formatX(xTicks[xt]));
    }

    svg.appendChild(svgEl("line", {
      x1: MARGIN.left, y1: MARGIN.top + innerH, x2: MARGIN.left + innerW, y2: MARGIN.top + innerH, "class": "axis-line"
    }));
    svg.appendChild(svgEl("line", {
      x1: MARGIN.left, y1: MARGIN.top, x2: MARGIN.left, y2: MARGIN.top + innerH, "class": "axis-line"
    }));

    addText(svg, {
      x: MARGIN.left + innerW / 2, y: H - 12, "class": "tick-label", "text-anchor": "middle"
    }, initialState.xMode === "author_date" ? "author_date" : "commit_index");
    addText(svg, {
      x: 14, y: MARGIN.top + innerH / 2, "class": "tick-label",
      "text-anchor": "middle", transform: "rotate(-90 14 " + (MARGIN.top + innerH / 2) + ")"
    }, initialState.metric);

    if (axes.length === 0) {
      addText(svg, { x: MARGIN.left + innerW / 2, y: MARGIN.top + innerH / 2, "class": "empty-note" },
        "Select at least one axis.");
    } else if (!yVals.length) {
      addText(svg, { x: MARGIN.left + innerW / 2, y: MARGIN.top + innerH / 2, "class": "empty-note" },
        "No measured " + initialState.metric + " values in this view (unknown is not zero).");
    }

    // Event markers along the top of the plot.
    var inViewEvents = viewEvents(domain);
    for (var evi = 0; evi < inViewEvents.length; evi++) {
      var ev = inViewEvents[evi];
      var evx = xScale(eventX(ev));
      var marker = svgEl("path", {
        d: "M " + evx + " " + (MARGIN.top - 4) + " l -4 -8 l 8 0 z",
        "class": "event-marker " + (ev.type === "retirement" ? "retirement" : "accretion")
      });
      var title = svgEl("title");
      title.textContent = ev.type + " " + ev.axis + " " + ev.metric + " " + formatNum(ev.delta) + " @ " + String(ev.commit || "").slice(0, 10);
      marker.appendChild(title);
      svg.appendChild(marker);
    }

    // Series lines with gaps for unknown values.
    var drawDots = visible.length <= 400;
    for (var si = 0; si < axes.length; si++) {
      var axis = axes[si];
      var color = axisColor(axis);
      var d = "";
      var penDown = false;
      var dots = [];
      for (var pi = 0; pi < points.length; pi++) {
        var pt = points[pi];
        var pxv = xValue(pt, pi);
        if (!isNum(pxv) || pxv < domain[0] || pxv > domain[1]) {
          penDown = false;
          continue;
        }
        var ap = axisPoint(pt, axis);
        var val = metricValue(ap, initialState.metric);
        if (val === null) {
          penDown = false;
          continue;
        }
        var cx = xScale(pxv);
        var cy = yScale(val);
        d += (penDown ? " L " : " M ") + cx.toFixed(2) + " " + cy.toFixed(2);
        penDown = true;
        if (drawDots) dots.push([cx, cy]);
      }
      if (d) {
        svg.appendChild(svgEl("path", { d: d.trim(), "class": "series-line", stroke: color }));
      }
      if (drawDots) {
        for (var di = 0; di < dots.length; di++) {
          svg.appendChild(svgEl("circle", {
            cx: dots[di][0].toFixed(2), cy: dots[di][1].toFixed(2), r: 2.5,
            "class": "series-dot", fill: color
          }));
        }
      }
    }

    var guide = svgEl("line", {
      x1: 0, y1: MARGIN.top, x2: 0, y2: MARGIN.top + innerH, "class": "hover-guide"
    });
    guide.style.display = "none";
    svg.appendChild(guide);

    var brush = svgEl("rect", { x: 0, y: MARGIN.top, width: 0, height: innerH, "class": "brush" });
    brush.style.display = "none";
    svg.appendChild(brush);

    var overlay = svgEl("rect", {
      x: MARGIN.left, y: MARGIN.top, width: innerW, height: innerH, "class": "plot-overlay"
    });
    svg.appendChild(overlay);

    attachInteractions(overlay, guide, brush, xScale, domain, innerW);

    renderEventsList(inViewEvents);
  }

  function attachInteractions(overlay, guide, brush, xScale, domain, innerW) {
    var dragStart = null;
    var dragging = false;

    function svgPoint(evt) {
      var rect = svg.getBoundingClientRect();
      var sx = rect.width > 0 ? W / rect.width : 1;
      var sy = rect.height > 0 ? H / rect.height : 1;
      return {
        x: (evt.clientX - rect.left) * sx,
        y: (evt.clientY - rect.top) * sy,
        clientX: evt.clientX,
        clientY: evt.clientY
      };
    }

    function clampPlot(x) {
      return Math.max(MARGIN.left, Math.min(MARGIN.left + innerW, x));
    }

    function nearestPoint(xval) {
      var best = null;
      var bestDist = Infinity;
      for (var i = 0; i < points.length; i++) {
        var xv = xValue(points[i], i);
        if (!isNum(xv) || xv < domain[0] || xv > domain[1]) continue;
        var px = xScale(xv);
        var dist = Math.abs(px - xval);
        if (dist < bestDist) {
          bestDist = dist;
          best = { p: points[i], x: xv, px: px, i: i };
        }
      }
      return best;
    }

    function hideTooltip() {
      guide.style.display = "none";
      clearChildren(tooltip);
    }

    function showTooltip(hit) {
      guide.style.display = "";
      guide.setAttribute("x1", hit.px);
      guide.setAttribute("x2", hit.px);

      clearChildren(tooltip);
      var title = document.createElement("div");
      title.className = "tt-title";
      title.textContent = String(hit.p.commit || "(no commit)").slice(0, 12);
      tooltip.appendChild(title);

      if (hit.p.subject) {
        var subj = document.createElement("div");
        subj.className = "tt-subject";
        subj.textContent = hit.p.subject;
        tooltip.appendChild(subj);
      }

      var meta = document.createElement("div");
      meta.className = "tt-meta";
      meta.textContent = String(hit.p.author_date || "unknown date") +
        " · commit_index " + commitIndexOf(hit.p, hit.i) +
        " · files " + (isNum(hit.p.files_changed) ? hit.p.files_changed : "unknown") +
        " · renames " + (isNum(hit.p.renames) ? hit.p.renames : "unknown");
      tooltip.appendChild(meta);

      var axes = selectedAxes();
      if (axes.length) {
        var table = document.createElement("table");
        var head = document.createElement("tr");
        ["axis", initialState.metric, "status", "coverage", "confidence"].forEach(function (h) {
          var th = document.createElement("th");
          th.textContent = h;
          head.appendChild(th);
        });
        table.appendChild(head);
        for (var i = 0; i < axes.length; i++) {
          var axis = axes[i];
          var a = axisPoint(hit.p, axis);
          var row = document.createElement("tr");
          var cells = [
            axis,
            formatNum(metricValue(a, initialState.metric)),
            a && a.status ? a.status : "unknown",
            a && isNum(a.coverage) ? formatNum(a.coverage) : "unknown",
            a && isNum(a.confidence) ? formatNum(a.confidence) : "unknown"
          ];
          cells.forEach(function (c, idx) {
            var td = document.createElement("td");
            td.textContent = c;
            if (idx === 0) td.style.color = axisColor(axis);
            row.appendChild(td);
          });
          table.appendChild(row);
        }
        tooltip.appendChild(table);
      }

      var wrapRect = chartWrap.getBoundingClientRect();
      var scaleX = wrapRect.width > 0 ? svg.getBoundingClientRect().width / W : 1;
      var scaleY = wrapRect.height > 0 ? svg.getBoundingClientRect().height / H : 1;
      var left = (svg.getBoundingClientRect().left - wrapRect.left) + hit.px * scaleX + 12;
      var top = (svg.getBoundingClientRect().top - wrapRect.top) + MARGIN.top * scaleY + 8;
      var maxLeft = wrapRect.width - 240;
      if (left > maxLeft) left = Math.max(4, hit.px * scaleX - 250);
      tooltip.style.left = Math.max(4, left) + "px";
      tooltip.style.top = Math.max(4, top) + "px";
      tooltip.hidden = false;
    }

    overlay.addEventListener("pointermove", function (evt) {
      var pt = svgPoint(evt);
      var px = clampPlot(pt.x);
      if (dragging && dragStart !== null) {
        var x0 = Math.min(dragStart, px);
        var x1 = Math.max(dragStart, px);
        brush.style.display = "";
        brush.setAttribute("x", x0);
        brush.setAttribute("width", x1 - x0);
        return;
      }
      hideTooltip();
      var hit = nearestPoint(px);
      if (hit) showTooltip(hit);
    });

    overlay.addEventListener("pointerleave", function () {
      if (!dragging) hideTooltip();
    });

    overlay.addEventListener("pointerdown", function (evt) {
      var pt = svgPoint(evt);
      dragStart = clampPlot(pt.x);
      dragging = true;
      if (overlay.setPointerCapture) {
        try { overlay.setPointerCapture(evt.pointerId); } catch (_err) { /* ignore */ }
      }
    });

    function finishDrag(evt) {
      if (!dragging) return;
      dragging = false;
      brush.style.display = "none";
      if (dragStart === null) return;
      var pt;
      if (evt && typeof evt.clientX === "number") {
        pt = svgPoint(evt);
      } else {
        return;
      }
      var px = clampPlot(pt.x);
      var x0 = Math.min(dragStart, px);
      var x1 = Math.max(dragStart, px);
      dragStart = null;
      if (x1 - x0 < 5) return;
      var t0 = (x0 - MARGIN.left) / innerW;
      var t1 = (x1 - MARGIN.left) / innerW;
      var newMin = domain[0] + t0 * (domain[1] - domain[0]);
      var newMax = domain[0] + t1 * (domain[1] - domain[0]);
      initialState.xMin = newMin;
      initialState.xMax = newMax;
      render();
    }

    overlay.addEventListener("pointerup", finishDrag);
    overlay.addEventListener("pointercancel", function () {
      dragging = false;
      dragStart = null;
      brush.style.display = "none";
    });
  }

  function renderLegend() {
    if (!legend) return;
    clearChildren(legend);
    var axes = selectedAxes();
    axes.forEach(function (axis) {
      var item = document.createElement("span");
      item.className = "item";
      var sw = document.createElement("span");
      sw.className = "swatch line";
      sw.style.background = axisColor(axis);
      item.appendChild(sw);
      var label = document.createElement("span");
      label.textContent = axis;
      item.appendChild(label);
      legend.appendChild(item);
    });
    if (!axes.length) {
      var empty = document.createElement("span");
      empty.textContent = "No axes selected.";
      legend.appendChild(empty);
    }
  }

  function renderTrends() {
    if (!trendBody) return;
    clearChildren(trendBody);
    var axes = selectedAxes();
    var byKey = {};
    for (var i = 0; i < trends.length; i++) {
      var t = trends[i];
      if (!t) continue;
      byKey[t.axis + "|" + t.metric] = t;
    }
    axes.forEach(function (axis) {
      var t = byKey[axis + "|" + initialState.metric] || null;
      var row = document.createElement("tr");
      var status = t && t.status ? t.status : "unknown";
      var cells = [
        axis,
        status,
        t && isNum(t.points) ? String(t.points) : "0",
        t && isNum(t.total_points) ? String(t.total_points) : String(points.length),
        t ? formatNum(t.slope) : "unknown",
        t && isNum(t.slope_ci_low) && isNum(t.slope_ci_high)
          ? formatNum(t.slope_ci_low) + " .. " + formatNum(t.slope_ci_high)
          : "unknown",
        t ? formatNum(t.median_delta) : "unknown",
        t && t.note ? t.note : ""
      ];
      cells.forEach(function (c, idx) {
        var td = document.createElement("td");
        td.textContent = c;
        if (idx === 4 || idx === 5 || idx === 6) td.className = "num";
        if (idx === 7) td.className = "note";
        row.appendChild(td);
      });
      trendBody.appendChild(row);
    });
  }

  function renderEventsList(inView) {
    if (!eventList) return;
    clearChildren(eventList);
    if (eventNote) eventNote.textContent = "";
    var cap = 100;
    var shown = inView.slice(0, cap);
    shown.forEach(function (e) {
      var li = document.createElement("li");
      var kind = e.type === "retirement" ? "retirement" : "accretion";
      var badge = document.createElement("span");
      badge.className = "ev-" + kind;
      badge.textContent = kind;
      li.appendChild(badge);
      li.appendChild(document.createTextNode(
        " " + (e.axis || "unknown") + " " + (e.metric || "unknown") +
        " delta " + formatNum(e.delta) +
        " @ index " + (isNum(e.index) ? e.index : "unknown") +
        " commit " + String(e.commit || "").slice(0, 10) +
        (e.burst ? " (burst)" : "")
      ));
      eventList.appendChild(li);
    });
    if (eventNote && inView.length > cap) {
      eventNote.textContent = "Showing first " + cap + " of " + inView.length + " events in view.";
    }
    if (inView.length === 0) {
      var li = document.createElement("li");
      li.className = "muted";
      li.textContent = "No accretion or retirement events for this metric and axis selection in view.";
      eventList.appendChild(li);
    }
  }

  function buildFilteredCSV() {
    var axes = selectedAxes();
    var header = [
      "point_index", "commit_index", "x_value", "axis", "status", initialState.metric,
      "coverage", "confidence", "commit", "author_date", "subject"
    ];
    var rows = [header.join(",")];
    var domain = currentDomain();
    for (var i = 0; i < points.length; i++) {
      var p = points[i];
      var xv = xValue(p, i);
      if (domain && initialState.xMin !== null && initialState.xMax !== null) {
        if (!isNum(xv) || xv < initialState.xMin || xv > initialState.xMax) continue;
      }
      var xOut = "";
      if (initialState.xMode === "author_date") {
        xOut = p && p.author_date ? String(p.author_date) : "";
      } else if (isNum(xv)) {
        xOut = String(Math.round(xv));
      }
      for (var ai = 0; ai < axes.length; ai++) {
        var axis = axes[ai];
        var a = axisPoint(p, axis);
        var mv = metricValue(a, initialState.metric);
        var row = [
          String(pointIndex(p, i)),
          String(commitIndexOf(p, i)),
          xOut,
          axis,
          a && a.status ? a.status : "unknown",
          mv === null ? "" : String(mv),
          a && isNum(a.coverage) ? String(a.coverage) : "",
          a && isNum(a.confidence) ? String(a.confidence) : "",
          p && p.commit ? String(p.commit) : "",
          p && p.author_date ? String(p.author_date) : "",
          p && typeof p.subject === "string" ? p.subject : ""
        ];
        rows.push(row.map(csvCell).join(","));
      }
    }
    return rows.join("\r\n") + "\r\n";
  }

  function csvCell(value) {
    var s = String(value === null || value === undefined ? "" : value);
    if (/[",\r\n]/.test(s)) {
      return "\"" + s.replace(/"/g, "\"\"") + "\"";
    }
    return s;
  }

  function syncControls() {
    metricSelect.value = initialState.metric;
    xSelect.value = initialState.xMode;
    var boxes = axisControls.querySelectorAll("input[type=checkbox][name=axis]");
    for (var i = 0; i < boxes.length; i++) {
      boxes[i].checked = initialState.axes.indexOf(boxes[i].value) >= 0;
    }
  }

  metricSelect.addEventListener("change", function () {
    initialState.metric = METRICS.indexOf(metricSelect.value) >= 0 ? metricSelect.value : "density";
    render();
  });

  xSelect.addEventListener("change", function () {
    initialState.xMode = xSelect.value === "author_date" ? "author_date" : "commit_index";
    initialState.xMin = null;
    initialState.xMax = null;
    render();
  });

  axisControls.addEventListener("change", function () {
    initialState.axes = readAxisChecks();
    render();
  });

  if (resetZoomBtn) {
    resetZoomBtn.addEventListener("click", function () {
      initialState.xMin = null;
      initialState.xMax = null;
      render();
    });
  }

  if (resetViewBtn) {
    resetViewBtn.addEventListener("click", function () {
      initialState.metric = "density";
      initialState.xMode = "commit_index";
      initialState.axes = AXES.slice();
      initialState.xMin = null;
      initialState.xMax = null;
      syncControls();
      render();
    });
  }

  if (downloadBtn) {
    downloadBtn.addEventListener("click", function () {
      var csv = buildFilteredCSV();
      var blob = new Blob([csv], { type: "text/csv;charset=utf-8" });
      var url = URL.createObjectURL(blob);
      var a = document.createElement("a");
      a.href = url;
      a.download = "debt-history-view.csv";
      document.body.appendChild(a);
      a.click();
      document.body.removeChild(a);
      setTimeout(function () { URL.revokeObjectURL(url); }, 0);
    });
  }

  syncControls();
  render();
})();
