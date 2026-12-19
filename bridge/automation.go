package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/rock-lab/fedlite/internal/config"
	"github.com/rock-lab/fedlite/internal/contractor"
	"github.com/rock-lab/fedlite/internal/mesh"
	"github.com/rock-lab/fedlite/internal/react"
)

func (b *bridge) automationError(code string, err error) event {
	result := failure(code, nil)
	if err != nil {
		result["detail"] = b.engine.RedactChatText(err.Error())
	}
	return result
}

func (b *bridge) contractors(req request) event {
	switch req.Action {
	case "contractors_list":
		var installed []string
		for _, program := range []string{"codex", "claude", "hermes", "node"} {
			if _, err := exec.LookPath(program); err == nil {
				installed = append(installed, program)
			}
		}
		var profiles []event
		for _, profile := range config.ConfiguredContractors() {
			profiles = append(profiles, event{"profile": profile, "revision": profile.Fingerprint("")})
		}
		return event{"ok": true, "profiles": profiles, "installed": installed, "presets": contractor.SetupPresets()}
	case "contractor_remove":
		if err := config.DeleteContractor(req.Name, req.Revision); errors.Is(err, config.ErrContractorProfileChanged) {
			return failure("automation_conflict", nil)
		} else if err != nil {
			return b.automationError("automation_failed", err)
		}
		return event{"ok": true}
	}

	var profile contractor.Profile
	if err := json.Unmarshal(req.Settings, &profile); err != nil {
		return failure("automation_invalid", nil)
	}
	profile.Executable = strings.TrimSpace(profile.Executable)
	if err := profile.Validate(); err != nil {
		return b.automationError("automation_invalid", err)
	}
	if _, err := exec.LookPath(profile.Executable); err != nil {
		return failure("automation_executable_missing", nil)
	}
	settings := config.LoadGlobalSettings()
	index := slices.IndexFunc(settings.Contractors, func(p contractor.Profile) bool { return p.Name == profile.Name })
	if index < 0 && req.Revision != "" || index >= 0 && settings.Contractors[index].Fingerprint("") != req.Revision {
		return failure("automation_conflict", nil)
	}
	if req.Action == "contractor_save" {
		proof := b.testedContractor.Load()
		if proof == nil || req.CallID != proof.id ||
			profile.Fingerprint("") != proof.profile || proof.team != b.engine.Paths.TeamDir() ||
			proof.workspace != b.engine.Paths.WorkspaceDir() || time.Now().After(proof.expires) {
			return failure("automation_test_required", nil)
		}
		if index < 0 {
			settings.Contractors = append(settings.Contractors, profile)
		} else {
			settings.Contractors[index] = profile
		}
		if err := config.SaveGlobalSettings(settings); err != nil {
			return b.automationError("automation_failed", err)
		}
		b.testedContractor.CompareAndSwap(proof, nil)
		return event{"ok": true}
	}
	if !b.contractorTesting.CompareAndSwap(false, true) {
		return failure("automation_busy", nil)
	}
	team, workspace := b.engine.Paths.TeamDir(), b.engine.Paths.WorkspaceDir()
	go func() {
		defer b.contractorTesting.Store(false)
		ctx, cancel := context.WithTimeout(b.ctx, 35*time.Second)
		defer cancel()
		result := event{"ok": true}
		if err := contractor.TestProfile(ctx, profile, workspace); err != nil {
			result = failure("automation_test_failed", nil)
			result["detail"] = b.engine.Keystore.RedactManagedText(team, err.Error())
		} else {
			// The main request loop consumes the proof when saving this exact profile.
			proof := &contractorProbeProof{id: rand.Text(), profile: profile.Fingerprint(""), team: team,
				workspace: workspace, expires: time.Now().Add(2 * time.Minute)}
			b.testedContractor.Store(proof)
			result["proof"] = proof.id
		}
		result["type"], result["action"], result["id"], result["value"] = "response", req.Action, req.ID, req.Value
		b.hooks.emit(result)
	}()
	return event{"ok": true, "pending": true}
}

type contractorProbeProof struct {
	id, profile, team, workspace string
	expires                      time.Time
}

func (b *bridge) schedules(req request) event {
	engine := b.engine
	team := engine.Paths.TeamDir()
	if req.Action == "schedule_tools" {
		if _, ok := engine.Agents.GetAgent(req.Name); !ok {
			return failure("unknown_agent", nil)
		}
		return event{"ok": true, "agent": req.Name, "tools": react.ScheduledToolOptions(engine.Paths, engine.MCP, req.Name)}
	}
	jobs, err := engine.Keystore.Schedules(team)
	if err != nil {
		return b.automationError("automation_failed", err)
	}
	if req.Action == "get_schedules" {
		tasks := make([]config.Schedule, 0, len(jobs))
		for _, job := range jobs {
			tasks = append(tasks, job)
		}
		slices.SortFunc(tasks, func(a, b config.Schedule) int {
			return strings.Compare(a.Date+a.Time+a.ID, b.Date+b.Time+b.ID)
		})
		next := time.Now().Add(time.Minute)
		return event{"ok": true, "tasks": tasks, "team": team, "workspace": engine.Paths.WorkspaceDir(),
			"timezone": next.Location().String(), "date": next.Format("2006-01-02"), "time": next.Format("15:04")}
	}
	if req.Path != team || len(req.Secret) == 0 {
		return failure("automation_password", nil)
	}
	if req.Action == "delete_schedule" {
		if _, ok := jobs[req.Name]; !ok {
			return failure("automation_conflict", nil)
		}
		return b.finishScheduleWrite(engine.Keystore.DeleteSchedule(team, string(req.Secret), req.Name))
	}

	var input struct {
		config.Schedule
		Arguments map[string]string `json:"arguments"`
	}
	if err := json.Unmarshal(req.Settings, &input); err != nil {
		return failure("automation_invalid", nil)
	}
	job := input.Schedule
	if _, ok := engine.Agents.GetAgent(job.Agent); !ok {
		return failure("unknown_agent", nil)
	}
	if job.ID == "" {
		job.ID = rand.Text()
	} else if _, ok := jobs[job.ID]; !ok {
		return failure("automation_conflict", nil)
	}
	if job.Tools == nil || job.Workspace == "" || len(job.Prompt) > 8192 {
		return failure("automation_invalid", nil)
	}
	if !filepath.IsAbs(job.Workspace) {
		job.Workspace = filepath.Join(engine.Paths.WorkspaceDir(), job.Workspace)
	}
	workspace, err := contractor.ResolveFolder(job.Workspace, "")
	if err != nil {
		return b.automationError("automation_invalid", err)
	}
	job.Workspace = workspace
	paths := engine.Paths.Snapshot()
	paths.SetWorkspaceDir(workspace)
	options := react.ScheduledToolOptions(paths, engine.MCP, job.Agent)
	job.ExternalTools = make(map[string]config.ScheduleToolGrant)
	for _, name := range job.Tools {
		index := slices.IndexFunc(options, func(option react.ScheduledToolOption) bool { return option.ID == name })
		if index < 0 {
			return failure("automation_invalid", nil)
		}
		option := options[index]
		args := strings.TrimSpace(input.Arguments[name])
		if option.FixedArguments || option.OptionalArguments && args != "" {
			ctx, cancel := context.WithTimeout(b.ctx, 8*time.Second)
			grant, err := react.ScheduledGrant(ctx, paths, engine.MCP, job.Agent, name, args)
			cancel()
			if err != nil {
				return b.automationError("automation_invalid", err)
			}
			job.ExternalTools[name] = grant
		}
	}
	save := func() error { return engine.Keystore.SaveSchedule(team, string(req.Secret), job) }
	if req.CallID != "" {
		if engine.Mode() == react.ModeFullAuto {
			return failure("automation_conflict", nil)
		}
		return b.finishScheduleWrite(b.hooks.saveProposal(req.CallID, team, engine.Sessions.CurrentSessionID(), job, save))
	}
	return b.finishScheduleWrite(save())
}

func (b *bridge) finishScheduleWrite(err error) event {
	switch {
	case err == nil:
		return event{"ok": true}
	case errors.Is(err, config.ErrInvalidMasterPassword):
		return failure("automation_password", nil)
	case errors.Is(err, errProposalExpired):
		return failure("automation_conflict", nil)
	default:
		return b.automationError("automation_invalid", err)
	}
}

func (b *bridge) dispatchPolicy(req request) event {
	engine := b.engine
	team := engine.Paths.TeamDir()
	peers := mesh.PeerTeamNames(engine.Paths, "")
	if req.Action == "dispatch_policy_peers" {
		return event{"ok": true, "team": team, "peers": peers}
	}
	if req.Path != team || !slices.Contains(peers, req.Name) {
		return failure("automation_conflict", nil)
	}
	fingerprint, err := mesh.ScheduledDispatchFingerprint(engine.Paths, req.Name)
	if err != nil {
		return b.automationError("automation_invalid", err)
	}
	names := append(react.AdditionalDispatchToolNames(), react.ScheduledToolNames()...)
	names = append(names, "run_terminal_command", "resume_terminal_command")
	for _, profile := range config.Contractors() {
		if profile.Folder != "" {
			names = append(names, profile.ToolName())
		}
	}
	for _, tool := range engine.MCP.AllTools() {
		names = append(names, tool.Name)
	}
	for _, agent := range engine.Agents.AllAgents() {
		names, _ = b.activeSkillTools(agent.Name, names)
	}
	slices.Sort(names)
	names = slices.Compact(names)
	if req.Action == "dispatch_policy_get" {
		policy, err := engine.Keystore.IncomingDispatchPolicy(team, fingerprint)
		if err != nil {
			return b.automationError("automation_failed", err)
		}
		return event{"ok": true, "policy": policy, "tools": names, "peer": req.Name, "team": team, "revision": fingerprint}
	}
	if len(req.Secret) == 0 {
		return failure("automation_password", nil)
	}
	if req.Revision != fingerprint {
		return failure("automation_conflict", nil)
	}
	var policy config.IncomingDispatchPolicy
	if err := json.Unmarshal(req.Settings, &policy); err != nil {
		return failure("automation_invalid", nil)
	}
	for _, name := range policy.Tools {
		if _, ok := slices.BinarySearch(names, name); !ok {
			return failure("automation_invalid", nil)
		}
	}
	return b.finishScheduleWrite(engine.Keystore.SaveIncomingDispatchPolicy(team, fingerprint, string(req.Secret), policy))
}
