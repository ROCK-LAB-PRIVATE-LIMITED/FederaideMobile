import { htmlText, scriptText, scriptTextMap } from './uiText';

export const automationPanels = () => `
    <div id="automation-modal" class="modal-overlay">
        <div class="modal-dialog">
            <h2 id="automation-title"></h2>
            <div id="automation-body" class="modal-body"></div>
            <div class="modal-actions">
                <button class="modal-btn btn-secondary" id="automation-close">${htmlText('mobile_close')}</button>
            </div>
        </div>
    </div>
`;

export const automationView = () => `
    const automationText = ${scriptTextMap('mobile_automation_')};
    const automationModal = document.getElementById('automation-modal');
    const automationBody = document.getElementById('automation-body');
    const backgroundBadge = document.getElementById('btn-background-sessions');
    let automationPanel = '', automationDraft = null, scheduleProposal = null;
    let automationRequest = 0, backgroundTimer, backgroundSelected = '';
    let backgroundInputVisible = false, backgroundSnapshot = [], pendingBackgroundOpen = '';
    let automationTeam = '', automationSession = '';
    function updateAutomationScope(team, session) {
        if (team && team !== automationTeam) {
            closeAutomation();
            backgroundSnapshot = [];
            backgroundSelected = '';
            pendingBackgroundOpen = '';
            backgroundBadge.hidden = true;
            backgroundBadge.style.display = 'none';
            requestBackground();
        } else if (session && session !== automationSession && scheduleProposal) {
            closeAutomation();
        }
        if (team) automationTeam = team;
        if (session) automationSession = session;
    }
    const scheduleRepeats = ['once', 'hourly', 'daily', 'weekly', 'monthly', 'annually'];
    let contractorPresets = {};
    function automationNode(tag, text, parent = automationBody) {
        const node = document.createElement(tag);
        if (text) node.textContent = text;
        parent.appendChild(node);
        return node;
    }
    function automationButton(text, handler, parent = automationBody) {
        const button = automationNode('button', text, parent);
        button.type = 'button';
        button.className = 'modal-btn btn-secondary';
        button.onclick = handler;
        return button;
    }
    function automationField(parent, title, value, kind = 'text', options = []) {
        const row = automationNode('label', title, parent);
        row.className = 'form-group';
        const input = automationNode(kind === 'select' ? 'select' : kind === 'textarea' ? 'textarea' : 'input', '', row);
        input.className = kind === 'checkbox' ? '' : 'form-control';
        if (kind === 'select') {
            for (const [key, label] of options) automationNode('option', label, input).value = key;
        } else if (kind === 'checkbox') {
            input.type = 'checkbox';
            input.checked = value === true;
            return input;
        } else if (kind !== 'textarea') input.type = kind;
        input.value = value ?? '';
        return input;
    }
    function automationSend(action, args = {}) {
        const value = String(++automationRequest);
        sendToBridge({ action, ...args, value });
        return value;
    }
    function automationTitle(panel, title) {
        automationPanel = panel;
        document.getElementById('automation-title').textContent = title;
        automationBody.replaceChildren();
        automationModal.style.display = 'flex';
    }
    function resetScheduleForm() {
        if (scheduleProposal) sendToBridge({ action: 'decline_schedule', call_id: scheduleProposal.call_id });
        scheduleProposal = null;
        automationPanel = '';
        automationDraft = null;
        automationRequest++;
    }
    function closeAutomation() {
        resetScheduleForm();
        automationModal.style.display = 'none';
    }
    document.getElementById('automation-close').onclick = closeAutomation;
    document.getElementById('btn-tray-contractors').onclick = () => { toggleDrawer(false); openContractors(); };
    backgroundBadge.onclick = openBackgroundSessions;
    document.addEventListener('keydown', event => {
        if (event.key === 'Escape' && automationModal.style.display === 'flex' && !activeInteraction) {
            event.preventDefault();
            closeAutomation();
        }
        if (event.ctrlKey && !event.altKey && !event.shiftKey && event.key.toLowerCase() === 'x' &&
            !window.getSelection()?.toString() &&
            document.activeElement?.selectionStart === document.activeElement?.selectionEnd) {
            event.preventDefault();
            if (automationPanel === 'background') closeAutomation();
            else openBackgroundSessions();
        }
    });
    function openContractors(arg = '') {
        if (arg && arg !== 'add' && !arg.startsWith('edit ')) return false;
        closeAutomation();
        automationTitle('contractors', automationText.contractors);
        automationDraft = { contractorCommand: arg };
        automationSend('contractors_list');
    }
    function showContractors(message, command = '') {
        automationTitle('contractors', automationText.contractors);
        contractorPresets = Object.fromEntries((message.presets || []).map(preset => [preset.format, preset]));
        const programs = message.installed || [];
        automationNode('p', programs.length ? automationText.detected + ' ' + programs.join(', ') : automationText.none_detected);
        automationButton(automationText.add_contractor, () => editContractor(null));
        for (const row of message.profiles || []) {
            const label = row.profile.name + ' · ' + row.profile.executable;
            const actions = automationNode('div', '');
            actions.className = 'contractor-profile-actions';
            automationButton(label, () => editContractor(row), actions);
            const remove = automationButton(${scriptText('mobile_delete')}, () => confirmContractorRemoval(row), actions);
            remove.setAttribute('aria-label', formatMobileText(automationText.remove_named_contractor, { name: row.profile.name }));
        }
        if (command === 'add') editContractor(null);
        if (command.startsWith('edit ')) {
            const match = (message.profiles || []).find(row => row.profile.name === command.slice(5).trim());
            if (match) editContractor(match);
            else automationNode('p', automationText.conflict);
        }
    }
    function editContractor(row) {
        automationTitle('contractor_edit', automationText.contractors);
        const profile = row?.profile || {};
        const preset = profile.format || 'codex-app-server';
        const initial = contractorPresets[preset] || {};
        const format = automationField(automationBody, automationText.format, preset, 'select',
            Object.keys(contractorPresets).map(value => [value, automationText["preset_" + value] || value]));
        const name = automationField(automationBody, automationText.name, profile.name);
        name.readOnly = !!row;
        const executable = automationField(automationBody, automationText.executable, profile.executable ?? initial.executable);
        const args = automationField(automationBody, automationText.argv, (profile.arguments ?? initial.arguments ?? []).join('\\n'), 'textarea');
        const folder = automationField(automationBody, automationText.folder, profile.folder);
        const timeout = automationField(automationBody, automationText.timeout, profile.timeout_seconds ?? 0, 'number');
        const exitCode = automationField(automationBody, automationText.exit_code, profile.permission_exit_code ?? 0, 'number');
        const approval = automationField(automationBody, automationText.approval, profile.approval_mode || 'ask', 'select',
            ['ask', 'defer', 'stop', 'yolo'].map(key => [key, automationText['approval_' + key]]));
        const details = automationField(automationBody, automationText.details, profile.approval_view || 'compact', 'select',
            ['compact', 'full'].map(key => [key, automationText['details_' + key]]));
        const replies = automationNode('div', '');
        const approvalReply = automationField(replies, automationText.approval_reply, profile.approval_reply);
        const denialReply = automationField(replies, automationText.denial_reply, profile.denial_reply);
        approvalReply.placeholder = 'y';
        denialReply.placeholder = 'n';
        automationNode('small', automationText.reply_help, replies);
        const showReplies = () => {
            replies.hidden = !['text', 'json', 'codex', 'claude', 'hermes', 'protocol'].includes(format.value);
        };
        showReplies();
        format.onchange = () => {
            showReplies();
            const choice = contractorPresets[format.value];
            executable.value = choice.executable;
            args.value = (choice.arguments || []).join('\\n');
        };
        const feedback = automationNode('p', '');
        feedback.setAttribute('role', 'status');
        const test = automationButton(automationText.test_save, () => {
            const settings = { name: name.value.trim(), format: format.value, executable: executable.value.trim(),
                arguments: args.value ? args.value.split('\\n') : [], folder: folder.value.trim(),
                timeout_seconds: Number(timeout.value), permission_exit_code: Number(exitCode.value),
                approval_mode: approval.value, approval_view: details.value };
            if (!replies.hidden) {
                if (approvalReply.value) settings.approval_reply = approvalReply.value;
                if (denialReply.value) settings.denial_reply = denialReply.value;
            }
            const revision = row?.revision || '';
            test.disabled = true;
            feedback.textContent = automationText.testing;
            automationDraft = { settings, revision, feedback, test };
            automationSend('contractor_test', { settings, revision });
        });
        if (row) automationButton(${scriptText('mobile_delete')}, () => confirmContractorRemoval(row));
        automationButton(automationText.back, () => openContractors());
    }
    function confirmContractorRemoval(row) {
        automationTitle('contractor_delete', automationText.contractors);
        automationNode('p', formatMobileText(automationText.remove_contractor, { name: row.profile.name }));
        const feedback = automationNode('p', '');
        feedback.setAttribute('role', 'status');
        const actions = automationNode('div', '');
        actions.className = 'modal-actions';
        const cancel = automationButton(${scriptText('mobile_cancel')}, () => openContractors(), actions);
        const remove = automationButton(${scriptText('mobile_delete')}, () => {
            remove.disabled = true;
            automationSend('contractor_remove', { name: row.profile.name, revision: row.revision });
        }, actions);
        remove.className = 'modal-btn btn-danger';
        automationDraft = { feedback, remove };
        cancel.focus();
    }
    function openSchedulesModal(proposal = null) {
        closeAutomation();
        scheduleProposal = proposal;
        automationTitle('schedules', automationText.schedules);
        automationSend('get_schedules');
    }
    function showSchedules(message) {
        automationTitle('schedules', automationText.schedules);
        if (scheduleProposal) return editSchedule(message, {
            ...scheduleProposal, is_active: true, tools: scheduleProposal.contractor_resume ? [] : ['search_web'],
        });
        const tasks = message.tasks || [];
        automationButton(automationText.add_schedule, () => editSchedule(message));
        if (!tasks.length) automationNode('p', automationText.no_schedules);
        for (const task of tasks) {
            const row = automationNode('div', '');
            row.className = 'form-group';
            automationButton(task.agent_name + ' · ' + task.date_str + ' ' + task.time_str + ' · ' + automationText[task.repeat],
                () => editSchedule(message, task), row);
            automationNode('p', task.prompt, row);
            if (!task.is_active) automationNode('p', automationText.inactive, row);
        }
    }
    function editSchedule(message, task = {}) {
        automationTitle('schedule_edit', automationText.schedules);
        const name = automationField(automationBody, ${scriptText('agent_046')}, task.agent_name || cachedAgents[0]?.name,
            'select', cachedAgents.map(agent => [agent.name, agent.name]));
        const date = automationField(automationBody, automationText.date, task.date_str || message.date, 'date');
        const time = automationField(automationBody, automationText.time + ' · ' + (message.timezone || ''), task.time_str || message.time, 'time');
        const repeat = automationField(automationBody, automationText.repeat, task.repeat || 'once', 'select',
            scheduleRepeats.map(value => [value, automationText[value]]));
        const folder = automationField(automationBody, automationText.folder, task.workspace || message.workspace);
        const prompt = automationField(automationBody, ${scriptText('mobile_task_prompt')}, task.prompt, 'textarea');
        prompt.maxLength = 8192;
        prompt.rows = 5;
        const active = automationField(automationBody, automationText.enabled, task.is_active ?? true, 'checkbox');
        const automatic = automationField(automationBody, automationText.automatic, task.automatic, 'checkbox');
        const memory = automationField(automationBody, automationText.memory, task.state?.memory, 'checkbox');
        const affect = automationField(automationBody, automationText.affect, task.state?.affect, 'checkbox');
        const tools = automationNode('fieldset', '');
        automationNode('legend', automationText.tools, tools);
        const resume = task.contractor_resume;
        if (resume) {
            name.disabled = repeat.disabled = folder.readOnly = true;
            tools.hidden = true;
            automationNode('p', formatMobileText(automationText.resume_target, { tool: toolDisplayName(resume.tool), reference: resume.reference }));
        }
        const feedback = automationNode('p', '');
        feedback.setAttribute('role', 'status');
        const rows = new Map();
        const selected = new Set(task.tools ?? ['search_web']);
        const inputs = Object.fromEntries(Object.entries(task.external_tools || {}).map(([key, grant]) => [key, grant.arguments]));
        const save = automationButton(${scriptText('mobile_ide_save')}, () => {
            const settings = { id: task.id || '', agent_name: name.value, date_str: date.value, time_str: time.value,
                repeat: repeat.value, workspace: folder.value.trim(), prompt: prompt.value.trim(), is_active: active.checked,
                automatic: automatic.checked, state: { memory: memory.checked, affect: affect.checked },
                tools: [], arguments: {} };
            if (resume) settings.contractor_resume = resume;
            for (const [id, row] of rows) {
                if (!row.selected.checked) continue;
                settings.tools.push(id);
                if (row.input) settings.arguments[id] = row.input.value.trim();
            }
            appWebView?.postMessage(JSON.stringify({ type: '_schedule_authorize', action: 'save_schedule',
                call_id: scheduleProposal?.call_id, path: message.team, settings }));
        });
        function loadTools() {
            save.disabled = true;
            rows.clear();
            tools.replaceChildren(automationNode('legend', automationText.tools, tools));
            automationDraft = {
                feedback, tools, save, name, rows, selected, inputs,
                toolRequest: automationSend('schedule_tools', { name: name.value }),
            };
        }
        if (!resume) {
            name.onchange = loadTools;
            loadTools();
        }
        if (task.id) automationButton(${scriptText('mobile_delete_schedule')}, () => appWebView?.postMessage(JSON.stringify({
            type: '_schedule_authorize', action: 'delete_schedule', path: message.team, name: task.id, summary: task.prompt,
        })));
        automationButton(automationText.back, () => openSchedulesModal());
    }
    function showScheduleTools(message) {
        const draft = automationDraft;
        if (!draft?.tools || message.value !== draft.toolRequest || message.agent !== draft.name.value) return;
        for (const tool of message.tools || []) {
            const label = (tool.Group ? tool.Group + ' · ' : '') + tool.Label;
            const selected = automationField(draft.tools, label, draft.selected.has(tool.ID), 'checkbox');
            let input;
            if (tool.FixedArguments || tool.OptionalArguments) {
                input = automationField(draft.tools, automationText.arguments + (tool.Inputs ? ' · ' + tool.Inputs : ''),
                    draft.inputs[tool.ID] ?? tool.Template, 'textarea');
                input.parentElement.hidden = !selected.checked;
                selected.onchange = () => { input.parentElement.hidden = !selected.checked; };
            }
            draft.rows.set(tool.ID, { selected, input });
        }
        draft.save.disabled = false;
    }
    function openDispatchPolicy() {
        closeAutomation();
        automationTitle('dispatch', automationText.dispatch);
        automationSend('dispatch_policy_peers');
    }
    function showDispatchPeers(message) {
        automationTitle('dispatch', automationText.dispatch);
        if (!message.peers?.length) automationNode('p', automationText.no_peers);
        for (const peer of message.peers || []) {
            automationButton(peer, () => automationSend('dispatch_policy_get', { name: peer, path: message.team }));
        }
    }
    function editDispatchPolicy(message) {
        automationTitle('dispatch_edit', automationText.dispatch);
        automationNode('h3', message.peer);
        const state = message.policy.state || {};
        const memory = automationField(automationBody, automationText.memory, state.memory, 'checkbox');
        const affect = automationField(automationBody, automationText.affect, state.affect, 'checkbox');
        const tools = automationNode('fieldset', '');
        automationNode('legend', automationText.tools, tools);
        const selected = new Map((message.tools || []).map(tool => [tool, automationField(tools, toolDisplayName(tool),
            message.policy.tools?.includes(tool), 'checkbox')]));
        automationButton(${scriptText('mobile_ide_save')}, () => appWebView?.postMessage(JSON.stringify({
            type: '_schedule_authorize', action: 'dispatch_policy_save', path: message.team,
            name: message.peer, revision: message.revision,
            settings: { tools: [...selected].filter(([, field]) => field.checked).map(([tool]) => tool),
                state: { memory: memory.checked, affect: affect.checked } },
        })));
        automationButton(automationText.back, openDispatchPolicy);
    }
    function openBackgroundSessions() {
        if (automationPanel !== 'background') closeAutomation();
        automationTitle('background', automationText.background);
        renderBackground();
        requestBackground();
    }
    function requestBackground() {
        if (backgroundTimer) return;
        backgroundTimer = setTimeout(() => {
            backgroundTimer = null;
            const selection = automationPanel === 'background' ? backgroundSelected : '';
            sendToBridge({ action: 'background_sessions', session_id: selection, value: selection });
        }, 130);
    }
    function renderBackground() {
        if (automationPanel !== 'background') return;
        const previous = document.getElementById('background-transcript');
        const atBottom = !previous || previous.scrollHeight - previous.scrollTop - previous.clientHeight < 30;
        const scroll = previous?.scrollTop || 0;
        let view = backgroundSnapshot.find(s => s.id === backgroundSelected);
        if (!view && backgroundSnapshot.length) {
            if (backgroundSelected && pendingBackgroundOpen === backgroundSelected) return;
            backgroundSelected = backgroundSnapshot[0].id;
            view = backgroundSnapshot[0];
            requestBackground();
        }
        if (!view) {
            automationBody.replaceChildren();
            automationNode('p', automationText.no_background);
            return;
        }
        let selection = document.getElementById('background-selection');
        let transcript = previous;
        if (!selection) {
            selection = automationField(automationBody, automationText.background, '', 'select');
            selection.id = 'background-selection';
            selection.onchange = () => {
                backgroundSelected = selection.value;
                backgroundInputVisible = false;
                renderBackground();
                requestBackground();
            };
            transcript = automationNode('div', '');
            transcript.id = 'background-transcript';
            transcript.style.cssText = 'max-height:42vh;overflow:auto;overflow-wrap:anywhere;';
            automationNode('div', '').id = 'background-pending';
            const input = automationField(automationBody, automationText.message, '', 'textarea');
            input.maxLength = 8192;
            input.id = 'background-interject';
            const toggle = automationButton(automationText.toggle_input, () => {
                backgroundInputVisible = !backgroundInputVisible;
                renderBackground();
                if (backgroundInputVisible) input.focus();
            });
            toggle.id = 'background-toggle';
            const send = automationButton(automationText.send, () => {
                if (!input.value.trim()) return;
                sendToBridge({ action: 'background_send', session_id: backgroundSelected, text: input.value.trim() });
                input.value = '';
            });
            send.id = 'background-send';
        }
        selection.replaceChildren();
        for (const session of backgroundSnapshot) {
            automationNode('option', session.title + ' · ' + automationText[session.state], selection).value = session.id;
        }
        selection.value = view.id;
        transcript.replaceChildren();
        if (view.prompt) automationNode('p', view.prompt, transcript);
        for (const item of view.items || []) {
            if (item.type === 'ai_delta') {
                const paragraph = automationNode('div', '', transcript);
                paragraph.className = 'message-content';
                paragraph.innerHTML = renderMarkdownText(item.content);
            } else if (item.summary || item.content || item.tool_name) {
                const description = item.tool_name === 'search_web'
                    ? (item.type === 'tool_result' || item.type === 'tool_error' ? searchOutcome(item.search_failed || item.type === 'tool_error') : '')
                    : contractorOutput(item.tool_name, item.summary) || item.text || item.content;
                const line = automationNode('p', [item.tool_name ? toolDisplayName(item.tool_name) : '', description].filter(Boolean).join(' · '), transcript);
                line.style.whiteSpace = 'pre-wrap';
            }
        }
        transcript.scrollTop = atBottom ? transcript.scrollHeight : scroll;
        const pending = document.getElementById('background-pending');
        const interactions = view.pending || [];
        const pendingKey = view.id + ':' + interactions.map(item => item.call_id).sort().join(',');
        if (pending.dataset.key !== pendingKey) {
            pending.dataset.key = pendingKey;
            pending.replaceChildren();
            for (const item of interactions) {
                automationButton(item.tool_name ? toolDisplayName(item.tool_name) : automationText.review, () => {
                    if (item.type === 'terminal_input') {
                        const panel = automationNode('fieldset', '', pending);
                        automationNode('legend', item.command || view.agent, panel);
                        if (item.prompt) automationNode('p', item.prompt, panel);
                        const input = automationField(panel, automationText.message, '', item.secret ? 'password' : 'text');
                        input.autocomplete = 'off';
                        const answer = operation => {
                            sendToBridge({ action: 'tool_response', call_id: item.call_id, approved: operation !== 'abort',
                                operation, response: operation === 'input' ? input.value : '' });
                            panel.remove();
                            requestBackground();
                        };
                        automationButton(automationText.send, () => answer('input'), panel);
                        automationButton(${scriptText('mobile_lite_terminal_delegate')}, () => answer('delegate'), panel);
                        automationButton(${scriptText('mobile_cancel')}, () => answer('abort'), panel);
                        input.focus();
                    } else if (item.type === 'clarification') showToolModal({
                        ...item, background: true, agent_name: item.agent, tool_name: 'get_user_clarification',
                        arguments: { question: item.question, options: item.options },
                    });
                    else if (item.type === 'confirm_team_dispatch') showToolModal({
                        ...item, background: true, agent_name: item.sender, tool_name: 'team_dispatch',
                        arguments: { instruction: item.instruction, attachments: item.attachments },
                    });
                    else showToolModal({ ...item, background: true, agent_name: item.agent });
                }, pending);
                if (item.tool_name === 'scheduled_run') automationButton(automationText.snooze, () => {
                    sendToBridge({ action: 'tool_response', call_id: item.call_id, approved: false, response: 'snooze' });
                    requestBackground();
                }, pending);
            }
        }
        const canSend = view.state === 'running' || view.state === 'waiting';
        document.getElementById('background-toggle').hidden = !canSend;
        document.getElementById('background-send').hidden = !canSend || !backgroundInputVisible;
        document.getElementById('background-interject').parentElement.hidden = !canSend || !backgroundInputVisible;
    }
    function receiveAutomation(msg) {
        if (msg.type === 'background_changed') { if (msg.team === automationTeam) requestBackground(); return; }
        if (msg.type === 'background_notice' || msg.type === 'background_open') {
            if (msg.team !== automationTeam) return;
            if (msg.type === 'background_open') {
                backgroundSelected = pendingBackgroundOpen = msg.session_id;
                openBackgroundSessions();
            } else {
                const status = msg.state === 'waiting' ? ${scriptText('mobile_background_needs_attention')} : ${scriptText('mobile_background_finished')};
                showNotice([msg.agent, status].filter(Boolean).join(' · '));
                requestBackground();
            }
            return;
        }
        if (msg.type === 'schedule_proposal') {
            if (scheduleProposal) {
                sendToBridge({ action: 'decline_schedule', call_id: msg.call_id });
                return;
            }
            openSchedulesModal(msg);
            return;
        }
        if (msg.type === 'schedule_proposal_cancelled') {
            if (scheduleProposal?.call_id === msg.call_id) closeAutomation();
            return;
        }
        if (msg.action === 'background_sessions') {
            if (msg.team !== automationTeam) return;
            if (automationPanel === 'background' && msg.value !== backgroundSelected && backgroundSelected) {
                requestBackground();
                return;
            }
            backgroundSnapshot = msg.sessions || [];
            pendingBackgroundOpen = '';
            const count = backgroundSnapshot.filter(session => session.state !== 'complete').length;
            backgroundBadge.hidden = !count;
            backgroundBadge.textContent = count || '';
            backgroundBadge.style.display = count ? '' : 'none';
            renderBackground();
            return;
        }
        if (msg.action === 'background_send') {
            if (!msg.ok) showNotice(msg.error, false);
            requestBackground();
            return;
        }
        if (msg.value && msg.value !== String(automationRequest)) return;
        if (!msg.ok) {
            const detail = [msg.error, msg.detail].filter(Boolean).join(' · ');
            if (automationDraft?.feedback) automationDraft.feedback.textContent = detail;
            else showNotice(detail, false);
            if (automationDraft?.test) automationDraft.test.disabled = false;
            if (automationDraft?.remove) automationDraft.remove.disabled = false;
            return;
        }
        if (msg.pending) return;
        switch (msg.action) {
            case 'contractors_list':
                if (automationPanel === 'contractors') showContractors(msg, automationDraft?.contractorCommand);
                break;
            case 'contractor_test':
                if (automationPanel === 'contractor_edit' && automationDraft?.settings) {
                    const { settings, revision } = automationDraft;
                    automationSend('contractor_save', { settings, revision, call_id: msg.proof });
                }
                break;
            case 'contractor_save':
            case 'contractor_remove':
                if (automationPanel.startsWith('contractor')) openContractors();
                showNotice(msg.action === 'contractor_remove' ? automationText.contractor_deleted : automationText.saved, true);
                break;
            case 'get_schedules':
                if (automationPanel === 'schedules') showSchedules(msg);
                break;
            case 'schedule_tools': showScheduleTools(msg); break;
            case 'dispatch_policy_peers':
                if (automationPanel === 'dispatch') showDispatchPeers(msg);
                break;
            case 'dispatch_policy_get':
                if (automationPanel === 'dispatch') editDispatchPolicy(msg);
                break;
            case 'dispatch_policy_save':
                if (automationPanel === 'dispatch_edit') openDispatchPolicy();
                showNotice(automationText.saved, true);
                break;
            case 'save_schedule':
            case 'delete_schedule':
                scheduleProposal = null;
                if (automationPanel.startsWith('schedule')) openSchedulesModal();
                showNotice(automationText.saved, true);
                break;
        }
    }
`;
