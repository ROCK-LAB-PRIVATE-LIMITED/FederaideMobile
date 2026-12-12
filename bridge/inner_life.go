package main

import (
	"math"
	"sort"

	"github.com/rock-lab/fedlite/internal/affect"
)

type innerLifeAxis struct {
	ID     string  `json:"id"`
	Label  string  `json:"label"`
	Value  float64 `json:"value"`
	Min    float64 `json:"min"`
	Max    float64 `json:"max"`
	Mood   float64 `json:"mood"`
	Acute  float64 `json:"acute"`
	Anchor string  `json:"anchor"`
}

func affectAxis(axis affect.AxisDef, mood, acute map[string]float64, weight float64) innerLifeAxis {
	base, ok := mood[axis.ID]
	if !ok {
		base = axis.Baseline
	}
	impulse := acute[axis.ID]
	value := math.Min(axis.Max, math.Max(axis.Min, base+weight*impulse))
	return innerLifeAxis{ID: axis.ID, Label: axis.Label, Value: value, Mood: base, Acute: impulse,
		Min: axis.Min, Max: axis.Max, Anchor: affect.PickAnchor(value, axis.Anchors)}
}

func (b *bridge) innerLife(req request) event {
	engine := b.engine
	if req.Value == "inspector_refresh" {
		// Opening or refreshing the inspector also picks up edits made to agent files.
		engine.Agents.LoadAgents()
	}
	agent := engine.ActiveAgent()
	if req.Name != "" {
		var ok bool
		agent, ok = engine.Agents.GetAgent(req.Name)
		if !ok {
			return failure("unknown_agent", nil)
		}
	}
	if agent.Name == "" {
		return failure("unknown_agent", nil)
	}

	noMemory := engine.Sessions.IsNoMemory()
	sessionID := engine.Sessions.CurrentSessionID()
	agents := engine.Agents.AllAgents()

	summary := affect.GetInspectorSummary(engine.Paths, agent, noMemory, sessionID, agents)
	showReleaseStatus := summary.Enabled && summary.NSFWEnabled && !noMemory
	data := event{"agent_name": agent.Name, "color": agent.Color, "enabled": summary.Enabled,
		"nsfw_enabled": summary.NSFWEnabled, "yearning": showReleaseStatus && summary.ReleaseStatus.Available,
		"afterglow": showReleaseStatus && summary.ReleaseStatus.RecentActivation,
		"is_nomem":  noMemory, "mood_label": summary.MoodLabel, "salience": summary.Salience,
		"expressiveness": summary.Expressiveness, "sensitivity": summary.Sensitivity, "resilience": summary.Resilience,
		"desires": summary.State.Desires, "sentiments": summary.Sentiments, "carryover": summary.State.LastSessionEndingContext}
	if !summary.Enabled {
		return event{"ok": true, "data": data}
	}

	state := summary.State
	weight := affect.GetAcuteEffectiveWeight(&summary.Schema)
	var weather, dormant, drives []innerLifeAxis
	for _, axis := range affect.GetVisibleAxes(summary.Schema, agent, noMemory) {
		switch axis.LayerGroup {
		case "affect", "self_contained", "situational_predicate":
			value := affectAxis(axis, state.Mood, state.Acute, weight)
			// Match the pinned Fedlite inspector's dormant threshold.
			if value.Value >= 0.05 || math.Abs(value.Value-axis.Baseline) >= 0.03 {
				weather = append(weather, value)
			} else {
				dormant = append(dormant, value)
			}
		case "drive":
			drives = append(drives, affectAxis(axis, state.Drives, nil, 0))
		}
	}
	sort.SliceStable(weather, func(i, j int) bool {
		if weather[i].Value == weather[j].Value {
			return weather[i].ID < weather[j].ID
		}
		return weather[i].Value > weather[j].Value
	})
	data["weather"], data["dormant"], data["drives"] = weather, dormant, drives

	names := map[string]bool{"User": true}
	for _, item := range agents {
		names[item.Name] = true
	}
	for name := range state.Relations {
		names[name] = true
	}
	delete(names, agent.Name)
	targets := []string{"User"}
	delete(names, "User")
	for name := range names {
		targets = append(targets, name)
	}
	sort.Strings(targets[1:])

	axes := affect.GetVisibleRelationalAxes(summary.Schema, agent, noMemory)
	relationships := make([]event, 0, len(targets))
	for _, name := range targets {
		relation := state.Relations[name]
		if relation == nil {
			relation = affect.MakeFreshRelation(summary.Schema, 0)
		}
		rows := make([]innerLifeAxis, 0, len(axes))
		for _, axis := range axes {
			rows = append(rows, affectAxis(axis, relation.Mood, relation.Acute, weight))
		}
		relationships = append(relationships, event{"name": name, "is_user": name == "User", "axes": rows})
	}
	data["relationships"] = relationships
	return event{"ok": true, "data": data}
}
