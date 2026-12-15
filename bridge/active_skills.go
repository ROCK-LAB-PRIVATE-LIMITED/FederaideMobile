package main

import (
	"slices"

	"github.com/rock-lab/fedlite/internal/activeskill"
	"github.com/rock-lab/fedlite/internal/memory"
	"github.com/rock-lab/fedlite/internal/react"
)

func (b *bridge) activeSkillNames(agent string) []string {
	library := activeskill.Library{Team: b.engine.Paths.TeamDir(), Agent: agent}
	names := []string{}
	for _, skill := range library.List() {
		names = append(names, skill.Name)
	}
	return names
}

func (b *bridge) activeSkillTools(agent string, tools []string) ([]string, []string) {
	lifecycle := react.ActiveSkillManagementTools()
	tools = append(tools, lifecycle...)
	active := []string{}
	for _, name := range b.activeSkillNames(agent) {
		if !slices.Contains(tools, name) {
			tools = append(tools, name)
			active = append(active, name)
		}
	}
	return tools, active
}

func (b *bridge) skillList() event {
	agent := b.engine.ActiveAgent().Name
	return event{
		"ok": true, "agent": agent, "skills": memory.ListPassiveSkillNames(b.engine.Paths, agent),
		"active_skills": b.activeSkillNames(agent),
	}
}
