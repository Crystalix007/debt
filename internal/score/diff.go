package score

import (
	"github.com/Crystalix007/debt/internal/model"
)

const deltaEpsilon = 0.0001

// Diff compares two revision reports axis-by-axis and unit-by-unit.
func Diff(base, head *model.Report) *model.DiffReport {
	out := &model.DiffReport{
		SchemaVersion: model.DiffSchemaVersion,
		ToolVersion:   model.ToolVersion,
		ConfigHash:    head.ConfigHash,
		Base:          model.RevSummary{Rev: base.Repo.Rev, Commit: base.Repo.Commit},
		Head:          model.RevSummary{Rev: head.Repo.Rev, Commit: head.Repo.Commit},
		Axes:          []model.AxisDelta{},
		UnitsAdded:    []string{},
		UnitsRemoved:  []string{},
		Worsened:      []model.UnitChange{},
		Improved:      []model.UnitChange{},
	}
	baseAxes := make(map[string]model.AxisSummary, len(base.Axes))
	for _, a := range base.Axes {
		baseAxes[a.Axis] = a
	}
	headAxes := make(map[string]model.AxisSummary, len(head.Axes))
	for _, a := range head.Axes {
		headAxes[a.Axis] = a
	}
	for _, axis := range model.Axes {
		ba, bok := baseAxes[axis]
		ha, hok := headAxes[axis]
		if !bok && !hok {
			continue
		}
		d := model.AxisDelta{Axis: axis}
		if bok {
			d.Base = copyPtr(ba.Density)
			d.BaseCoverage = ba.Coverage
			d.BaseMass = copyPtr(ba.Mass)
		}
		if hok {
			d.Head = copyPtr(ha.Density)
			d.HeadCoverage = ha.Coverage
			d.HeadMass = copyPtr(ha.Mass)
		}
		if d.Base != nil && d.Head != nil {
			d.Delta = model.FloatPtr(*d.Head - *d.Base)
		}
		if d.BaseMass != nil && d.HeadMass != nil {
			d.DeltaMass = model.FloatPtr(*d.HeadMass - *d.BaseMass)
		}
		out.Axes = append(out.Axes, d)
	}

	baseUnits := make(map[string]model.Unit, len(base.Units))
	for _, u := range base.Units {
		baseUnits[u.ID] = u
	}
	headUnits := make(map[string]model.Unit, len(head.Units))
	for _, u := range head.Units {
		headUnits[u.ID] = u
	}
	for id := range headUnits {
		if _, ok := baseUnits[id]; !ok {
			out.UnitsAdded = append(out.UnitsAdded, id)
		}
	}
	for id := range baseUnits {
		if _, ok := headUnits[id]; !ok {
			out.UnitsRemoved = append(out.UnitsRemoved, id)
		}
	}

	baseSev := UnitAxisSeverities(base)
	headSev := UnitAxisSeverities(head)
	for uid, hAxes := range headSev {
		bAxes, ok := baseSev[uid]
		if !ok {
			continue
		}
		u := headUnits[uid]
		for axis, hs := range hAxes {
			bs, ok := bAxes[axis]
			if !ok {
				continue
			}
			delta := hs.severity - bs.severity
			if delta > deltaEpsilon {
				out.Worsened = append(out.Worsened, model.UnitChange{
					UnitID: uid, Kind: u.Kind, Path: u.Path, Axis: axis,
					Base: bs.severity, Head: hs.severity, Delta: model.Round6(delta),
				})
			} else if delta < -deltaEpsilon {
				out.Improved = append(out.Improved, model.UnitChange{
					UnitID: uid, Kind: u.Kind, Path: u.Path, Axis: axis,
					Base: bs.severity, Head: hs.severity, Delta: model.Round6(delta),
				})
			}
		}
	}
	model.SortDiffReport(out)
	return out
}

func copyPtr(p *float64) *float64 {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}
