import { scriptText, scriptTextMap } from './uiText';

export const chatActivity = () => `
        const pendingToolCards = new Map();
        const agentShellCards = new Map();
        const isTerminalTool = name => name === 'run_terminal_command' || name === 'resume_terminal_command';

        const workerRefinements = new Map();
        let workerRefinementSequence = 0;
        let chatSessionID = '';
        let turnStatusTimer;
        const turnQueue = document.getElementById('turn-queue');
        const turnQueueLabel = document.getElementById('turn-queue-label');
        const turnQueueResume = document.getElementById('turn-queue-resume');

        function renderTurnQueue(msg) {
            chatSessionID = msg.session_id || chatSessionID;
            const queued = msg.queued || [];
            const notes = [];
            if (queued.length) notes.push(formatMobileText(${scriptText('mobile_lite_queued_agents')}, { agents: queued.join(', ') }));
            if (msg.paused) notes.push(${scriptText('mobile_lite_queue_paused')});
            turnQueueLabel.textContent = notes.join(' · ');
            turnQueue.hidden = !notes.length;
            turnQueueResume.hidden = !msg.paused;
            clearTimeout(turnStatusTimer);
            if (msg.busy) turnStatusTimer = setTimeout(() => sendToBridge({ action: 'get_turn_status' }), 1800);
        }

        turnQueueResume.onclick = () => {
            turnQueueResume.hidden = true;
            sendToBridge({ action: 'input', text: '@resume' });
            sendToBridge({ action: 'get_turn_status' });
        };

        function activityText(parent, text, tag = 'div') {
            const element = document.createElement(tag);
            element.textContent = text;
            parent.appendChild(element);
            return element;
        }

        function diffRows(before, after) {
            function lines(text) {
                if (!text) return [];
                return text.replace(/\\r\\n/g, '\\n').split('\\n');
            }
            const oldLines = lines(before);
            const newLines = lines(after);
            const rows = [];
            let i = 0, j = 0;
            while (i < oldLines.length && j < newLines.length && oldLines[i] === newLines[j]) {
                rows.push([' ', ++i, ++j, oldLines[i - 1]]);
            }
            let oldEnd = oldLines.length, newEnd = newLines.length;
            while (oldEnd > i && newEnd > j && oldLines[oldEnd - 1] === newLines[newEnd - 1]) {
                oldEnd--; newEnd--;
            }
            const width = newEnd - j + 1;
            const height = oldEnd - i + 1;
            if (width * height <= 40000) {
                const table = new Uint16Array(width * height);
                const beginI = i, beginJ = j;
                for (let a = oldEnd - 1; a >= beginI; a--) {
                    for (let b = newEnd - 1; b >= beginJ; b--) {
                        const k = (a - beginI) * width + b - beginJ;
                        table[k] = oldLines[a] === newLines[b] ?
                            table[k + width + 1] + 1 : Math.max(table[k + width], table[k + 1]);
                    }
                }
                while (i < oldEnd && j < newEnd) {
                    const k = (i - beginI) * width + j - beginJ;
                    if (oldLines[i] === newLines[j]) rows.push([' ', ++i, ++j, oldLines[i - 1]]);
                    else if (table[k + width] >= table[k + 1]) rows.push(['-', ++i, '', oldLines[i - 1]]);
                    else rows.push(['+', '', ++j, newLines[j - 1]]);
                }
            }
            while (i < oldEnd) rows.push(['-', ++i, '', oldLines[i - 1]]);
            while (j < newEnd) rows.push(['+', '', ++j, newLines[j - 1]]);
            while (i < oldLines.length) rows.push([' ', ++i, ++j, oldLines[i - 1]]);
            return rows;
        }

        function appendDiff(parent, change, open = false) {
            const rows = diffRows(change.before, change.after);
            const added = rows.filter(row => row[0] === '+').length;
            const removed = rows.filter(row => row[0] === '-').length;
            if (!added && !removed) return false;
            const details = document.createElement('details');
            details.className = 'diff-file';
            const summary = activityText(details, change.path, 'summary');
            const stats = activityText(summary, '', 'span');
            stats.className = 'diff-stats';
            activityText(stats, '+' + added, 'span').className = 'diff-added';
            activityText(stats, ' −' + removed, 'span').className = 'diff-removed';
            function expand() {
                if (!details.open || details.querySelector('.diff-lines')) return;
                const body = document.createElement('div');
                body.className = 'diff-lines';
                const visible = new Set();
                rows.forEach((row, index) => {
                    if (row[0] !== ' ') for (let n = Math.max(0, index - 2); n <= index + 2; n++) visible.add(n);
                });
                let skipped = false;
                for (let index = 0; index < rows.length; index++) {
                    if (body.childElementCount >= 500) {
                        activityText(body, ${scriptText('mobile_lite_diff_more')});
                        break;
                    }
                    if (!visible.has(index)) {
                        if (!skipped) activityText(body, '⋯');
                        skipped = true;
                        continue;
                    }
                    skipped = false;
                    const [kind, oldLine, newLine, code] = rows[index];
                    const line = document.createElement('div');
                    line.className = 'diff-line';
                    line.dataset.kind = kind;
                    activityText(line, oldLine, 'span').className = 'diff-number';
                    activityText(line, newLine, 'span').className = 'diff-number';
                    activityText(line, kind, 'span').className = 'diff-sign';
                    activityText(line, code, 'code');
                    body.appendChild(line);
                }
                details.appendChild(body);
            }
            details.addEventListener('toggle', expand);
            parent.appendChild(details);
            details.open = open;
            expand();
            return true;
        }

        function showWorkspaceDiff(parent, changes) {
            const opened = new Set(Array.from(parent.querySelectorAll('.diff-file[open] summary'), row => row.firstChild?.textContent));
            parent.replaceChildren();
            if (!changes?.length) return;
            activityText(parent, ${scriptText('mobile_lite_workspace_changes')}, 'small');
            for (const change of changes) appendDiff(parent, change, opened.has(change.path));
        }

        function renderEditPreview(parent, name, args = {}, before, open = false) {
            if (name === 'edit_file' && (args.search || args.replace)) {
                return appendDiff(parent, { path: args.filepath || '', before: args.search || '', after: args.replace || '' }, open);
            }
            if (name === 'save_file' && typeof args.content === 'string') {
                if (typeof before === 'string') {
                    return appendDiff(parent, { path: args.filepath || '', before, after: args.content }, open);
                }
                if (open) return appendDiff(parent, { path: args.filepath || '', before: '', after: args.content }, open);
                activityText(parent, args.content.slice(0, 12000), 'pre');
                return true;
            }
            return false;
        }

        const toolLabels = ${scriptTextMap('mobile_lite_tool_label_')};

        function makeToolCard(msg, card) {
            const args = msg.arguments || {};
            if (!card) {
                hideWelcomeHero();
                card = document.createElement('section');
                card.className = 'lite-activity-card';
                card.style.setProperty('--activity-accent', getAgentColor(msg.agent));
                chatContainer.appendChild(card);
            }
            const frame = document.createElement('div');
            frame.className = 'tool-frame';
            const title = document.createElement('div');
            title.className = 'tool-heading';
            activityText(title, msg.tool_name === 'dispatch_subagent' ?
                ${scriptText('mobile_lite_workers')} : (toolLabels[msg.tool_name] || msg.tool_name), 'strong');
            const status = activityText(title, ${scriptText('mobile_lite_tool_pending')}, 'small');
            status.className = 'tool-status';
            frame.appendChild(title);
            activityText(frame, msg.agent, 'small').className = 'tool-agent';

            const target = args.filepath || args.command || args.session_id || args.url || args.query;
            if (typeof target === 'string' && target) activityText(frame, target, 'div').className = 'tool-target';

            const output = activityText(frame, '');
            const diff = activityText(frame, '');
            const changes = activityText(frame, '');
            card.appendChild(frame);
            chatContainer.scrollTop = chatContainer.scrollHeight;
            return { card, status, args, output, diff, changes };
        }

        function beginToolCard(msg) {
            const name = msg.tool_name;
            const args = msg.arguments || {};
            const key = JSON.stringify([msg.agent, name]);
            const queue = pendingToolCards.get(key) || [];
            const entry = makeToolCard(msg, isTerminalTool(name) ? agentShellCards.get(args.session_id) : null);
            if (isTerminalTool(name) && args.session_id) agentShellCards.set(args.session_id, entry.card);
            if (name === 'dispatch_subagent') {
                const tasks = Array.isArray(args.tasks) ? args.tasks : [args];
                for (const task of tasks) {
                    if (task?.task_description || task?.worker_id) activityText(entry.output, task.task_description || task.worker_id);
                    if (task?.stop_criteria) activityText(entry.output, task.stop_criteria, 'small');
                }
            }
            renderEditPreview(entry.diff, name, args, msg.before);
            queue.push(entry);
            pendingToolCards.set(key, queue);
        }

        function terminalCardOutput(entry, text, lastLine = '') {
            if (!entry.transcript) {
                const panel = document.createElement('details');
                panel.className = 'terminal-transcript';
                const summary = activityText(panel, ${scriptText('mobile_lite_terminal_output')}, 'summary');
                const tail = activityText(summary, '', 'span');
                tail.className = 'terminal-tail';
                const body = activityText(panel, '', 'pre');
                entry.output.appendChild(panel);
                entry.transcript = { body, tail };
            }
            const { body, tail } = entry.transcript;
            const follow = body.scrollHeight - body.scrollTop - body.clientHeight < 32;
            body.textContent = text;
            tail.textContent = lastLine || text.trimEnd().split('\\n').pop() || '';
            tail.hidden = !tail.textContent;
            if (follow) body.scrollTop = body.scrollHeight;
        }

        function markToolRunning(entry) {
            entry.status.dataset.state = 'running';
            entry.status.textContent = ${scriptText('mobile_lite_tool_running')};
        }

        function routeTerminalLog(msg) {
            const entry = pendingToolCards.get(JSON.stringify([msg.agent, 'run_terminal_command']))?.[0] ||
                pendingToolCards.get(JSON.stringify([msg.agent, 'resume_terminal_command']))?.[0];
            if (!entry) return false;
            const text = msg.content || '';
            if (text.startsWith('Running command: ') || text.startsWith('[TERM_WAIT]')) {
                entry.terminalRunning = true;
                markToolRunning(entry);
                const seconds = text.startsWith('[TERM_WAIT]') ? text.slice('[TERM_WAIT]'.length).trim() : '';
                if (seconds && !entry.streamText) {
                    terminalCardOutput(entry, '', formatMobileText(${scriptText('mobile_lite_terminal_wait_countdown')}, { seconds }));
                }
                return true;
            }
            if (!entry.terminalRunning) return false;
            entry.streamText = ((entry.streamText || '') + text + '\\n').slice(-16000);
            terminalCardOutput(entry, entry.streamText);
            return true;
        }

        function toolWaiting(msg) {
            const entry = pendingToolCards.get(JSON.stringify([msg.agent_name, msg.tool_name]))?.[0];
            if (!entry) return;
            entry.status.dataset.state = 'waiting';
            entry.status.textContent = ${scriptText('mobile_lite_tool_approval')};
        }

        function toolDecision(msg, approved) {
            const entry = pendingToolCards.get(JSON.stringify([msg.agent_name, msg.tool_name]))?.[0];
            if (!entry) return;
            if (approved) markToolRunning(entry);
            else {
                entry.status.dataset.state = 'error';
                entry.status.textContent = ${scriptText('mobile_lite_tool_rejected')};
            }
        }

        function terminalResultText(output, paused) {
            if (!paused) return output.replace(/^OUTPUT:\\r?\\n/, '');
            const [, body = ''] = output.split('Intermediate Output:\\n');
            return body.split('\\n\\nAvailable Actions:')[0].split('\\nSECURITY:')[0];
        }

        function receiveWorkspaceDiff(msg) {
            if (msg.type === 'shell_workspace_diff') {
                if (msg.session_id === shellID) showWorkspaceDiff(document.getElementById('terminal-changes'), msg.changes);
                return;
            }
            const entry = pendingToolCards.get(JSON.stringify([msg.agent, msg.tool_name]))?.[0];
            if (entry) showWorkspaceDiff(entry.changes, msg.changes);
        }

        function appendTerminalSummary(msg) {
            const entry = pendingToolCards.get(JSON.stringify([msg.agent, msg.tool_name]))?.[0];
            if (entry) appendOutput(entry.output, msg.content, ${scriptText('mobile_lite_workspace_changes')});
        }

        function appendOutput(parent, output, title, open = false) {
            if (!output) return;
            const details = document.createElement('details');
            details.open = open;
            activityText(details, title, 'summary');
            activityText(details, output, 'pre');
            parent.appendChild(details);
        }

        function renderWorkerReports(parent, raw) {
            let reports;
            try { reports = JSON.parse(raw.replace(/^Error: /, '')); } catch (_) {}
            if (!Array.isArray(reports)) return false;
            for (const report of reports) {
                if (!report?.worker_id) continue;
                const details = document.createElement('details');
                activityText(details, report.worker_id + (report.error ? ' · ' + ${scriptText('mobile_lite_worker_failed')} : ''), 'summary');
                for (const [label, value] of [
                    [${scriptText('mobile_lite_worker_report')}, report.report || report.error],
                    [${scriptText('mobile_lite_worker_criteria')}, report.stop_criteria_assessment],
                    [${scriptText('mobile_lite_worker_process')}, report.process],
                    [${scriptText('mobile_lite_worker_evidence')}, report.evidence],
                ]) {
                    if (!value) continue;
                    activityText(details, label, 'strong');
                    activityText(details, value, 'pre');
                }
                parent.appendChild(details);
            }
            return true;
        }

        function retryWorkerReport(id, session, agent, prefix, parent, printed) {
            if (!session) return;
            workerRefinements.set(id, { session, agent, prefix, parent, printed, remaining: 10 });
        }

        function pollWorkerReport(id) {
            const report = workerRefinements.get(id);
            if (!report || report.remaining-- <= 0) {
                workerRefinements.delete(id);
                return;
            }
            setTimeout(() => {
                if (!workerRefinements.has(id)) return;
                sendToBridge({ action: 'get_worker_report', value: id, session_id: report.session,
                    name: report.agent, text: report.prefix });
            }, 1200);
        }

        function receiveWorkerReport(msg) {
            const report = workerRefinements.get(msg.value);
            if (!report) return;
            if (!msg.content) {
                pollWorkerReport(msg.value);
                return;
            }
            report.printed.remove();
            renderWorkerReports(report.parent, msg.content);
            workerRefinements.delete(msg.value);
        }

        function finishToolCard(msg) {
            const name = msg.tool_name;
            const key = JSON.stringify([msg.agent, name]);
            const queue = pendingToolCards.get(key);
            const entry = queue?.shift() || makeToolCard(msg);
            if (!queue?.length) pendingToolCards.delete(key);
            const output = msg.summary || '';
            const failed = msg.type === 'tool_error' || /^Error:|^MCP Error:|^MCP Tool Execution Failed:|EXIT_ERROR:/.test(output);
            const rejected = output.includes('was rejected by the user');
            const paused = isTerminalTool(name) && output.startsWith('[TERMINAL PAUSED');
            entry.status.dataset.state = failed || rejected ? 'error' : paused ? 'waiting' : 'success';
            entry.status.textContent = rejected ? ${scriptText('mobile_lite_tool_rejected')} :
                failed ? ${scriptText('mobile_lite_tool_error')} :
                paused ? ${scriptText('mobile_lite_tool_paused')} : ${scriptText('mobile_done')};

            if (isTerminalTool(name)) {
                const sessionID = output.match(/^Session ID:\\s*(term_\\d+)\\s*$/m)?.[1];
                if (sessionID && !msg.silent) agentShellCards.set(sessionID, entry.card);
                const summary = terminalResultText(output, paused);
                const streamed = entry.streamText || '';
                const truncated = output.length > 4000 && output.endsWith('...');
                if (summary || streamed) terminalCardOutput(entry, truncated && streamed ? streamed : summary || streamed);
            } else if (name === 'dispatch_subagent') {
                if (!renderWorkerReports(entry.output, output)) {
                    const fallback = activityText(entry.output, '');
                    appendOutput(fallback, output, ${scriptText('mobile_lite_worker_report')});
                    if (output.endsWith('...') && !msg.silent) {
                        retryWorkerReport(String(++workerRefinementSequence), chatSessionID, msg.agent,
                            output.slice(0, 2000), entry.output, fallback);
                    }
                }
            } else {
                appendOutput(entry.output, output, ${scriptText('mobile_lite_tool_output')}, failed || rejected);
            }
        }

        function clearPendingToolCards(agent) {
            for (const [id, report] of workerRefinements) {
                if (report.agent === agent && !report.started) {
                    report.started = true;
                    pollWorkerReport(id);
                }
            }
            for (const [key, queue] of pendingToolCards) {
                if (JSON.parse(key)[0] !== agent) continue;
                for (const entry of queue) entry.status.textContent = ${scriptText('mobile_lite_tool_interrupted')};
                pendingToolCards.delete(key);
            }
        }

        const terminalPrompts = new Map();
        function showTerminalPrompt(msg) {
            const entry = pendingToolCards.get(JSON.stringify([msg.agent, 'resume_terminal_command']))?.[0];
            if (entry) {
                entry.status.dataset.state = 'waiting';
                entry.status.textContent = ${scriptText('mobile_lite_terminal_waiting')};
            }
            const card = agentShellCards.get(msg.session_id) ||
                makeToolCard({ ...msg, tool_name: 'resume_terminal_command' }).card;
            agentShellCards.set(msg.session_id, card);
            const form = document.createElement('form');
            form.className = 'terminal-prompt';
            if (!card.querySelector('pre') && msg.command) activityText(card, msg.command, 'pre');
            activityText(form, msg.session_id + ' · ' + ${scriptText('mobile_lite_terminal_waiting')}, 'strong');
            if (msg.prompt) activityText(form, msg.prompt, 'pre');
            const input = document.createElement('input');
            input.className = 'form-control';
            input.type = msg.secret ? 'password' : 'text';
            input.autocomplete = 'off';
            input.setAttribute('aria-label', ${scriptText('mobile_lite_submit_terminal')});
            form.appendChild(input);
            const controls = document.createElement('div');
            for (const [operation, label] of [
                ['input', ${scriptText('mobile_lite_submit_terminal')}],
                ['delegate', ${scriptText('mobile_lite_terminal_delegate')}],
                ['abort', ${scriptText('mobile_cancel')}],
            ]) {
                const button = activityText(controls, label, 'button');
                button.type = operation === 'input' ? 'submit' : 'button';
                button.className = 'modal-btn btn-secondary';
                if (operation !== 'input') button.onclick = () => answer(operation);
            }
            form.appendChild(controls);
            form.onsubmit = event => { event.preventDefault(); answer('input'); };
            function answer(operation) {
                if (!terminalPrompts.has(msg.call_id)) return;
                const response = operation === 'input' ? input.value : '';
                sendToBridge({ action: 'tool_response', call_id: msg.call_id, approved: operation !== 'abort', operation, response });
                if (entry && operation === 'input') markToolRunning(entry);
                cancelTerminalPrompt(msg.call_id);
            }
            terminalPrompts.set(msg.call_id, form);
            card.appendChild(form);
            form.scrollIntoView({ block: 'nearest' });
        }

        function cancelTerminalPrompt(id) {
            terminalPrompts.get(id)?.remove();
            terminalPrompts.delete(id);
        }

        function clearLiteActivity() {
            hideTerminal();
            for (const form of terminalPrompts.values()) form.remove();
            terminalPrompts.clear();
            pendingToolCards.clear();
            agentShellCards.clear();
            workerRefinements.clear();
            chatSessionID = '';
        }

`;
