import { htmlText, scriptTextMap } from './uiText';
import { ideCSVCode } from './ideCsv';

export const ideMarkup = () => `
<section id="mobile-ide" hidden aria-label="${htmlText('mobile_ide_title')}">
    <header class="ide-toolbar">
        <button type="button" id="ide-back">${htmlText('mobile_ide_back')}</button>
        <strong>${htmlText('mobile_ide_title')}</strong>
        <button type="button" id="ide-files">${htmlText('mobile_ide_files')}</button>
        <button type="button" id="ide-settings">${htmlText('mobile_ide_settings')}</button>
    </header>
    <div id="ide-tabs" role="tablist" aria-label="${htmlText('mobile_ide_tabs')}"></div>
    <div id="ide-message" role="status" hidden></div>
    <div id="ide-browser" class="ide-panel" hidden>
        <nav id="ide-breadcrumb" aria-label="${htmlText('mobile_ide_files')}"></nav>
        <div class="ide-toolbar">
            <input type="search" id="ide-filter" class="form-control" placeholder="${htmlText('mobile_ide_filter')}" aria-label="${htmlText('mobile_ide_filter')}">
            <button type="button" id="ide-new">${htmlText('mobile_ide_new')}</button>
            <button type="button" id="ide-workspace-actions">${htmlText('mobile_ide_workspace_actions')}</button>
        </div>
        <form class="ide-toolbar" id="ide-new-form" hidden>
            <input id="ide-new-name" class="form-control" aria-label="${htmlText('ide_new_file_placeholder')}" placeholder="${htmlText('ide_new_file_placeholder')}" required>
            <button type="submit">${htmlText('mobile_ide_open')}</button>
            <button type="button" id="ide-new-cancel">${htmlText('mobile_cancel')}</button>
        </form>
        <div id="ide-file-list"></div>
        <div class="ide-toolbar" id="ide-selection" hidden>
            <button type="button" id="ide-attach">${htmlText('mobile_ide_attach')}</button>
            <button type="button" id="ide-copy">${htmlText('mobile_ide_copy')}</button>
            <button type="button" id="ide-copy-ready" hidden>${htmlText('mobile_ide_copy_ready_button')}</button>
            <button type="button" id="ide-unmark">${htmlText('mobile_ide_unmark')}</button>
        </div>
    </div>
    <div id="ide-buffers" class="ide-panel" hidden></div>
    <form id="ide-run-settings" class="ide-panel" hidden>
        <h2>${htmlText('mobile_ide_settings')}</h2>
        <label for="ide-run-language">${htmlText('mobile_ide_language')}</label>
        <select id="ide-run-language" class="form-control"></select>
        <label for="ide-executable">${htmlText('mobile_ide_executable')}</label>
        <input id="ide-executable" class="form-control" autocomplete="off" autocapitalize="off" spellcheck="false">
        <label for="ide-flags">${htmlText('mobile_ide_flags')}</label>
        <textarea id="ide-flags" rows="3" class="form-control" autocomplete="off" autocapitalize="off" spellcheck="false"></textarea>
        <p>${htmlText('mobile_ide_runner_placeholders')}</p>
        <div class="ide-toolbar">
            <button type="submit">${htmlText('mobile_ide_save')}</button>
            <button type="button" id="ide-reset-runner">${htmlText('mobile_ide_reset')}</button>
            <button type="button" id="ide-close-settings">${htmlText('mobile_close')}</button>
        </div>
    </form>
    <div id="ide-runs" class="ide-panel" hidden></div>
    <div id="ide-confirm" hidden>
        <div role="alertdialog" aria-modal="true" aria-labelledby="ide-confirm-text">
            <p id="ide-confirm-text"></p>
            <button type="button" id="ide-confirm-yes">${htmlText('mobile_ide_discard')}</button>
            <button type="button" id="ide-confirm-no">${htmlText('mobile_cancel')}</button>
        </div>
    </div>
</section>`;

export const ideStyles = `
    #mobile-ide {
        position: fixed; inset: 0; z-index: 600; background: var(--bg-base); color: var(--text-main);
        display: flex; flex-direction: column; min-height: 0; min-width: 0;
    }
    #mobile-ide [hidden], #mobile-ide[hidden] { display: none !important; }
    #mobile-ide button {
        color: var(--text-main); background: var(--bg-surface); border: 1px solid var(--border-subtle);
        border-radius: 6px; padding: .45rem .58rem; font: inherit; cursor: pointer;
    }
    #mobile-ide button[disabled] { opacity: .55; }
    #mobile-ide button[aria-selected="true"], #mobile-ide button[aria-pressed="true"] { border-color: var(--brand-teal); }
    #mobile-ide .ide-toolbar {
        display: flex; gap: .35rem; align-items: center; padding: .38rem .55rem; flex-wrap: wrap;
        font-size: .78rem; border-bottom: 1px solid var(--border-subtle);
    }
    #mobile-ide > header { position: static; height: auto; mask-image: none; -webkit-mask-image: none; background: var(--bg-base); }
    #mobile-ide > header strong { margin-inline-end: auto; }
    #mobile-ide .form-control { min-width: 0; max-width: 100%; font-size: .82rem; }
    .ide-toolbar .form-control { width: auto; flex: 1 1 7rem; }
    #ide-tabs, #ide-breadcrumb { display: flex; overflow-x: auto; white-space: nowrap; gap: .35rem; padding: .38rem .55rem; }
    #ide-tabs > div { display: flex; flex: 0 0 auto; gap: 2px; }
    #ide-tabs [role="tab"] { max-width: 62vw; overflow: hidden; text-overflow: ellipsis; }
    #ide-message {
        padding: .35rem .65rem; font-size: .78rem; color: var(--brand-teal);
        background: var(--bg-surface); overflow-wrap: anywhere;
    }
    #ide-message[data-error="true"] { color: var(--brand-red); }
    .ide-panel { flex: 1; min-height: 0; min-width: 0; }
    #ide-browser, #ide-buffers, #ide-runs, .ide-buffer, .ide-run { display: flex; flex-direction: column; }
    #ide-run-settings { overflow: auto; padding: .9rem; }
    #ide-run-settings label, #ide-run-settings p { display: block; margin: .6rem 0 .2rem; font-size: .82rem; }
    #ide-run-settings textarea { font-family: var(--font-mono); }
    #ide-file-list { flex: 1; min-height: 0; overflow: auto; padding: .25rem .55rem; }
    .ide-file-row { display: flex; align-items: center; gap: .4rem; }
    #mobile-ide .ide-file-link {
        flex: 1; min-width: 0; background: transparent; border: none; text-align: start;
        white-space: nowrap; overflow: hidden; text-overflow: ellipsis;
    }
    .ide-buffer, .ide-run { flex: 1; min-height: 0; }
    .ide-stack { flex: 1; position: relative; min-height: 0; overflow: hidden; background: var(--code-block-bg); }
    .ide-stack > pre, .ide-stack > textarea {
        position: absolute; inset: 0; width: 100%; height: 100%;
        padding: .6rem; margin: 0; border: 0; background: transparent; overflow: auto;
        font: .84rem/1.52 var(--font-mono); letter-spacing: normal; tab-size: 4;
        white-space: pre; overflow-wrap: normal; word-break: normal; resize: none;
    }
    .ide-stack > pre { pointer-events: none; scrollbar-width: none; }
    .ide-stack pre code { display: inline; padding: 0; font: inherit; background: transparent; color: var(--text-main); }
    .ide-stack > textarea { color: transparent; caret-color: var(--text-main); outline: none; }
    .ide-stack > textarea::selection { background: color-mix(in srgb, var(--brand-teal) 34%, transparent); }
    .ide-stack[data-wrap="true"] > textarea, .ide-stack[data-wrap="true"] > pre {
        white-space: pre-wrap; overflow-wrap: anywhere;
    }
    .ide-csv, .ide-diff { flex: 1; min-height: 0; overflow: auto; }
    .ide-csv table { border-collapse: separate; border-spacing: 0; font: .8rem var(--font-mono); }
    .ide-csv th, .ide-csv td { border: 1px solid var(--border-subtle); vertical-align: top; }
    .ide-csv thead th { position: sticky; top: 0; background: var(--bg-surface); z-index: 1; }
    .ide-csv tbody th { padding: .28rem .42rem; color: var(--text-muted); }
    .ide-csv textarea {
        color: var(--text-main); background: transparent; border: 0; padding: .25rem;
        resize: vertical; display: block; width: 8rem; font: inherit;
    }
    .ide-csv-actions { position: sticky; left: 0; width: max-content; max-width: 100vw; }
    .ide-run-terminal { flex: 1; min-height: 0; padding: .35rem; background: #10151c; }
    #ide-confirm { position: absolute; inset: 0; display: grid; place-items: center; background: #0009; }
    #ide-confirm > div { max-width: 85%; padding: 1rem; background: var(--bg-surface); border-radius: 8px; }
    #ide-confirm p { margin-bottom: .6rem; }
`;

export const ideView = () => String.raw`
        const ideLabels = ${scriptTextMap('mobile_ide_')};
        ${ideCSVCode}
        const ideRoot = document.getElementById('mobile-ide');
        const ideTabs = document.getElementById('ide-tabs');
        const ideBrowser = document.getElementById('ide-browser');
        const ideBuffers = document.getElementById('ide-buffers');
        const ideRuns = document.getElementById('ide-runs');
        const ideSettingsForm = document.getElementById('ide-run-settings');
        const ideDirectory = new Map();
        const ideFiles = new Map();
        const ideExecutions = new Map();
        const ideRequests = new Map();
        let ideWorkspace = '';
        let ideActive = null;
        let ideRequestSequence = 0;
        let ideConfirm = null;
        let ideRunners = null;

        function ideNotice(text = '', error = false) {
            const box = document.getElementById('ide-message');
            box.textContent = text;
            box.dataset.error = String(error);
            box.hidden = !text;
        }

        function ideRequest(action, fields, respond) {
            const value = String(++ideRequestSequence);
            if (respond) ideRequests.set(value, respond);
            sendToBridge({ action, value, ...fields });
        }

        function receiveIDE(msg) {
            const respond = ideRequests.get(msg.value);
            ideRequests.delete(msg.value);
            if (respond) respond(msg);
            else if (!msg.ok && msg.code !== 'terminal_session_closed') ideNotice(msg.error, true);
        }

        function ideButton(parent, label, onClick) {
            const button = activityText(parent, label, 'button');
            button.type = 'button';
            button.onclick = onClick;
            return button;
        }

        function ideConfirmDiscard(text, action) {
            ideConfirm = action;
            document.getElementById('ide-confirm-text').textContent = text;
            document.getElementById('ide-confirm').hidden = false;
        }

        function dismissIDEConfirm(confirm = false) {
            const action = ideConfirm;
            ideConfirm = null;
            document.getElementById('ide-confirm').hidden = true;
            if (confirm) action?.();
        }

        document.getElementById('ide-confirm-yes').onclick = () => dismissIDEConfirm(true);
        document.getElementById('ide-confirm-no').onclick = () => dismissIDEConfirm();

        function closeMobileIDE() {
            if (!ideRoot.hidden) {
                dismissIDEConfirm();
                ideRoot.hidden = true;
                window.ReactNativeWebView?.postMessage(JSON.stringify({ type: '_ide_visibility', visible: false }));
                document.activeElement?.blur();
                return true;
            }
            return false;
        }

        function handleIDEBack() {
            if (ideConfirm) dismissIDEConfirm();
            else closeMobileIDE();
        }

        function updateIDEWorkspace(workspace) {
            if (!workspace || workspace === ideWorkspace) return;
            const previous = ideWorkspace;
            ideWorkspace = workspace;
            if (previous && !ideRoot.hidden) openMobileIDE('');
        }

        function showIDEPanel(panel) {
            if (ideRoot.hidden) window.ReactNativeWebView?.postMessage(JSON.stringify({ type: '_ide_visibility', visible: true }));
            ideRoot.hidden = false;
            [ideBrowser, ideBuffers, ideRuns, ideSettingsForm].forEach(node => { node.hidden = node !== panel; });
        }

        function ideFileKey(workspace, path) { return JSON.stringify([workspace, path]); }

        function renderIDETabs() {
            ideTabs.replaceChildren();
            for (const tab of [...ideFiles.values(), ...ideExecutions.values()]) {
                if (tab.workspace !== ideWorkspace) continue;
                const group = activityText(ideTabs, '');
                const name = tab.path.split('/').pop();
                const title = tab.kind === 'run' ? formatMobileText(ideLabels.run_tab, { file: name }) : (tab.dirty ? '● ' : '') + name;
                const label = ideButton(group, title, () => activateIDETab(tab));
                label.setAttribute('role', 'tab');
                label.setAttribute('aria-selected', String(tab === ideActive));
                label.title = tab.path;
                const close = ideButton(group, '×', () => closeIDETab(tab));
                close.setAttribute('aria-label', formatMobileText(ideLabels.close_tab, { file: name }));
            }
        }

        function activateIDETab(tab) {
            ++ideOpenSequence;
            ideActive = tab;
            ideNotice();
            const collection = tab.kind === 'run' ? ideExecutions : ideFiles;
            for (const item of collection.values()) item.node.hidden = item !== tab;
            showIDEPanel(tab.kind === 'run' ? ideRuns : ideBuffers);
            renderIDETabs();
            if (tab.kind === 'run') requestAnimationFrame(() => { if (ideActive === tab && !ideRoot.hidden) tab.fit.fit(); });
        }

        function closeIDETab(tab) {
            if (tab.pending) return;
            if (tab.kind === 'file' && tab.dirty) {
                ideConfirmDiscard(ideLabels.unsaved, () => removeIDETab(tab));
                return;
            }
            removeIDETab(tab);
        }

        function removeIDETab(tab) {
            if (tab.kind === 'run') {
                if (tab.running) ideRequest('ide_stop', { session_id: tab.key }, () => {});
                tab.observer?.disconnect();
                tab.term.dispose();
                ideExecutions.delete(tab.key);
            } else ideFiles.delete(tab.key);
            tab.node.remove();
            if (ideActive === tab) {
                const next = [...ideFiles.values(), ...ideExecutions.values()].reverse().find(item => item.workspace === ideWorkspace);
                if (next) activateIDETab(next);
                else openMobileIDE(ideDirectory.get(ideWorkspace)?.path || '');
            } else renderIDETabs();
        }

        let ideOpenSequence = 0;
        function openMobileIDE(path = '') {
            closeModals();
            toggleDrawer(false);
            chatInput.blur();
            ideActive = null;
            showIDEPanel(ideBrowser);
            renderIDETabs();
            loadIDEPath(path);
        }

        function loadIDEPath(path, replaceFile = null) {
            const key = ideFileKey(ideWorkspace, path);
            if (!replaceFile && ideFiles.has(key)) { activateIDETab(ideFiles.get(key)); return; }
            const sequence = ++ideOpenSequence;
            const expectedWorkspace = ideWorkspace;
            ideNotice(ideLabels.loading);
            ideRequest('ide_open', { path, workspace: ideWorkspace }, msg => {
                if (expectedWorkspace !== ideWorkspace || sequence !== ideOpenSequence || ideRoot.hidden) return;
                if (!msg.ok) { ideNotice(msg.error, true); return; }
                ideWorkspace = msg.workspace;
                ideNotice();
                if (msg.directory) {
                    const previous = ideDirectory.get(msg.workspace);
                    const state = { path: msg.path, items: msg.items, marked: previous?.marked || new Set() };
                    ideDirectory.set(msg.workspace, state);
                    document.getElementById('ide-filter').value = '';
                    showIDEPanel(ideBrowser);
                    renderIDEBrowser();
                } else {
                    const key = ideFileKey(msg.workspace, msg.path);
                    let file = ideFiles.get(key);
                    if (!file) file = createIDEFile(msg);
                    else if (replaceFile) resetIDEFile(file, msg);
                    activateIDETab(file);
                }
            });
        }

        function renderIDEBrowser() {
            const state = ideDirectory.get(ideWorkspace);
            if (!state) return;
            document.getElementById('ide-copy-ready').hidden = true;
            ideActive = null;
            renderIDETabs();
            const crumbs = document.getElementById('ide-breadcrumb');
            crumbs.replaceChildren();
            ideButton(crumbs, ideLabels.files, () => loadIDEPath('.'));
            if (state.path !== '.') {
                const parts = state.path.split('/');
                parts.forEach((part, index) => ideButton(crumbs, part, () => loadIDEPath(parts.slice(0, index + 1).join('/'))));
            }
            const list = document.getElementById('ide-file-list');
            list.replaceChildren();
            const filter = document.getElementById('ide-filter').value.toLowerCase();
            const items = state.items.filter(item => item.name.toLowerCase().includes(filter));
            if (!items.length) activityText(list, ideLabels.empty);
            for (const item of items) {
                const path = state.path === '.' ? item.name : state.path + '/' + item.name;
                const row = activityText(list, '');
                row.className = 'ide-file-row';
                const mark = document.createElement('input');
                mark.type = 'checkbox';
                mark.checked = state.marked.has(path);
                mark.setAttribute('aria-label', formatMobileText(ideLabels.mark, { file: item.name }));
                mark.onchange = () => {
                    if (mark.checked) state.marked.add(path); else state.marked.delete(path);
                    document.getElementById('ide-selection').hidden = state.marked.size === 0;
                    document.getElementById('ide-copy-ready').hidden = true;
                };
                row.appendChild(mark);
                const button = ideButton(row, (item.is_dir ? '▸ ' : '') + item.name, () => loadIDEPath(path));
                button.className = 'ide-file-link';
            }
            document.getElementById('ide-selection').hidden = state.marked.size === 0;
        }

        document.getElementById('ide-back').onclick = closeMobileIDE;
        document.getElementById('ide-files').onclick = () => openMobileIDE(ideDirectory.get(ideWorkspace)?.path || '');
        document.getElementById('ide-filter').oninput = renderIDEBrowser;
        document.getElementById('ide-workspace-actions').onclick = () => {
            const directory = ideDirectory.get(ideWorkspace)?.path;
            closeMobileIDE();
            openWorkspaceModal(directory && directory !== '.' ? directory : '');
        };
        document.getElementById('ide-new').onclick = () => {
            document.getElementById('ide-new-form').hidden = false;
            document.getElementById('ide-new-name').focus();
        };
        document.getElementById('ide-new-cancel').onclick = () => { document.getElementById('ide-new-form').hidden = true; };
        document.getElementById('ide-new-form').onsubmit = event => {
            event.preventDefault();
            const input = document.getElementById('ide-new-name');
            const name = input.value;
            const directory = ideDirectory.get(ideWorkspace)?.path || '.';
            if (!name.trim() || name === '.' || name === '..' || name.includes('/') || name.includes('\\')) {
                ideNotice(ideLabels.invalid_new, true);
                return;
            }
            const path = directory === '.' ? name : directory + '/' + name;
            const workspace = ideWorkspace;
            ideRequest('ide_save', { workspace, path, text: '', revision: '' }, msg => {
                if (workspace !== ideWorkspace) return;
                if (!msg.ok) { ideNotice(msg.error, true); return; }
                input.value = '';
                document.getElementById('ide-new-form').hidden = true;
                activateIDETab(createIDEFile({ ...msg, text: '' }));
            });
        };
        document.getElementById('ide-unmark').onclick = () => {
            ideDirectory.get(ideWorkspace).marked.clear();
            renderIDEBrowser();
        };
        document.getElementById('ide-attach').onclick = () => {
            const selected = ideDirectory.get(ideWorkspace)?.marked;
            if (!selected?.size) return;
            closeMobileIDE();
            for (const path of selected) {
                const tag = '&' + path.replace(/ /g, '\\ ');
                if (!chatInput.value.includes(tag)) chatInput.value = chatInput.value.trimEnd() + ' ' + tag + ' ';
            }
            adjustTextareaHeight();
            chatInput.focus();
        };
        document.getElementById('ide-copy').onclick = () => {
            const state = ideDirectory.get(ideWorkspace);
            if (!state?.marked.size) return;
            const marks = [...state.marked].sort();
            ideRequest('ide_copy', { workspace: ideWorkspace, args: marks }, msg => {
                if (ideBrowser.hidden || ideRoot.hidden || state !== ideDirectory.get(ideWorkspace) ||
                    marks.join('\n') !== [...state.marked].sort().join('\n')) return;
                if (!msg.ok) { ideNotice(msg.error, true); return; }
                const button = document.getElementById('ide-copy-ready');
                button.hidden = false;
                button.onclick = async () => {
                    button.hidden = true;
                    try { await navigator.clipboard.writeText(msg.text); }
                    catch (_) {
                        const textarea = document.createElement('textarea');
                        textarea.value = msg.text;
                        textarea.readOnly = true;
                        textarea.setAttribute('aria-label', ideLabels.copy);
                        ideBrowser.appendChild(textarea);
                        textarea.focus();
                        textarea.select();
                        let copied = false;
                        try { copied = document.execCommand('copy'); } catch (_) {}
                        if (!copied) {
                            textarea.onblur = () => textarea.remove();
                            ideNotice(ideLabels.copy_manual);
                            return;
                        }
                        textarea.remove();
                    }
                    ideNotice(msg.limited ? ideLabels.copied_limited : ideLabels.copied);
                };
                ideNotice(ideLabels.copy_ready);
            });
        };

        const ideLanguageAliases = {
            py: 'python', pyw: 'python', rs: 'rust', rb: 'ruby', sh: 'bash', zsh: 'bash', fish: 'bash',
            h: 'c', cc: 'cpp', cxx: 'cpp', hpp: 'cpp', mjs: 'javascript', cjs: 'javascript',
            js: 'javascript', jsx: 'javascript', ts: 'typescript', tsx: 'typescript',
            yml: 'yaml', htm: 'xml', html: 'xml', svg: 'xml', md: 'markdown', cs: 'csharp',
            kt: 'kotlin', kts: 'kotlin', f90: 'fortran', ps1: 'powershell', bat: 'dos', cmd: 'dos',
        };

        function ideSyntax(path) {
            const name = path.split('/').pop().toLowerCase();
            if (name === 'makefile' || name === 'dockerfile') return name;
            if (name === 'cmakelists.txt') return 'cmake';
            const extension = name.includes('.') ? name.split('.').pop() : '';
            return ideLanguageAliases[extension] || extension;
        }

        function syncIDEHighlight(buffer) {
            if (!buffer.stack || buffer.stack.hidden) return;
            const source = buffer.editor.value;
            const selected = buffer.syntax.value;
            const code = buffer.highlight;
            // Full highlighting is useful on ordinary source files. Very large
            // buffers keep the native editor responsive while still editable.
            try {
                if (source.length <= 160000 && selected && window.hljs?.getLanguage(selected)) {
                    code.innerHTML = window.hljs.highlight(source, { language: selected, ignoreIllegals: true }).value;
                } else code.textContent = source;
            } catch (_) { code.textContent = source; }
            code.appendChild(document.createTextNode('\n'));
            syncIDEEditorScroll(buffer);
        }

        function syncIDEEditorScroll(buffer) {
            buffer.preview.scrollTop = buffer.editor.scrollTop;
            buffer.preview.scrollLeft = buffer.editor.scrollLeft;
        }

        function setIDEDraft(file, text, editorHasValue = false) {
            file.draft = text;
            if (!editorHasValue) file.editor.value = text;
            const dirty = file.draft !== file.saved;
            if (dirty !== file.dirty) {
                file.dirty = dirty;
                renderIDETabs();
            }
        }

        function resetIDEFile(file, msg) {
            file.revision = msg.revision;
            file.language = msg.language;
            file.lineEnding = msg.text.includes('\r\n') ? '\r\n' : '\n';
            file.saved = msg.text.replace(/\r\n/g, '\n');
            file.opened = file.saved;
            file.externalText = null;
            file.externalRevision = null;
            file.csv = null;
            file.csvUndo = [];
            file.csvRedo = [];
            file.csvPage = file.csvColumnPage = 0;
            setIDEDraft(file, file.saved);
            if (file.mode === 'csv') showIDEFileMode(file, 'csv');
            else showIDEFileMode(file, 'source');
        }

        function createIDEFile(msg) {
            const node = activityText(ideBuffers, '');
            node.className = 'ide-buffer';
            const file = { kind: 'file', node, key: ideFileKey(msg.workspace, msg.path), path: msg.path, workspace: msg.workspace,
                mode: 'source', dirty: false, pending: false, csvPage: 0, csvColumnPage: 0 };
            ideFiles.set(file.key, file);
            const toolbar = activityText(node, '');
            toolbar.className = 'ide-toolbar';
            const save = ideButton(toolbar, ideLabels.save, () => saveIDEFileDraft(file));
            const run = ideButton(toolbar, ideLabels.run, () => saveIDEFileDraft(file, true));
            file.actions = [save, run];
            ideButton(toolbar, ideLabels.reload, () => {
                const reload = () => loadIDEPath(file.path, file);
                if (file.dirty) ideConfirmDiscard(ideLabels.unsaved, reload);
                else reload();
            });
            ideButton(toolbar, ideLabels.find, () => { file.search.hidden = !file.search.hidden; if (!file.search.hidden) file.needle.focus(); });
            ideButton(toolbar, ideLabels.go_line, () => { file.jump.hidden = !file.jump.hidden; if (!file.jump.hidden) file.lineInput.focus(); });
            const wrap = ideButton(toolbar, ideLabels.wrap, () => {
                const active = file.stack.dataset.wrap !== 'true';
                file.stack.dataset.wrap = String(active);
                file.editor.setAttribute('wrap', active ? 'soft' : 'off');
                wrap.setAttribute('aria-pressed', String(active));
                syncIDEEditorScroll(file);
            });
            wrap.setAttribute('aria-pressed', 'false');
            const diff = ideButton(toolbar, ideLabels.changes, () => showIDEFileMode(file, file.mode === 'diff' ? 'source' : 'diff'));
            diff.setAttribute('aria-pressed', 'false');
            file.diffButton = diff;
            if (/\.csv$/i.test(file.path)) {
                file.csvButton = ideButton(toolbar, ideLabels.csv, () => showIDEFileMode(file, file.mode === 'csv' ? 'source' : 'csv'));
            }
            const syntax = activityText(toolbar, '', 'select');
            syntax.className = 'form-control';
            syntax.setAttribute('aria-label', ideLabels.highlight);
            syntax.add(new Option(ideLabels.plain, ''));
            for (const name of (window.hljs?.listLanguages() || []).sort()) syntax.add(new Option(window.hljs.getLanguage(name)?.name || name, name));
            const initial = window.hljs?.getLanguage(ideSyntax(file.path));
            syntax.value = initial ? Array.from(syntax.options).find(option => window.hljs.getLanguage(option.value) === initial)?.value || '' : '';
            syntax.onchange = () => syncIDEHighlight(file);
            file.syntax = syntax;

            createIDESearch(file);
            const stack = activityText(node, '');
            stack.className = 'ide-stack';
            const preview = activityText(stack, '', 'pre');
            preview.setAttribute('aria-hidden', 'true');
            const highlight = activityText(preview, '', 'code');
            highlight.className = 'hljs';
            const editor = activityText(stack, '', 'textarea');
            editor.setAttribute('aria-label', formatMobileText(ideLabels.edit_file, { file: file.path }));
            for (const [key, value] of Object.entries({ wrap: 'off', spellcheck: 'false', autocapitalize: 'off', autocomplete: 'off', autocorrect: 'off' })) {
                editor.setAttribute(key, value);
            }
            Object.assign(file, { stack, preview, highlight, editor });
            file.diff = activityText(node, '');
            file.diff.className = 'ide-diff';
            file.grid = activityText(node, '');
            file.grid.className = 'ide-csv';
            editor.onscroll = () => syncIDEEditorScroll(file);
            editor.oninput = () => {
                file.csv = null;
                setIDEDraft(file, editor.value, true);
                clearTimeout(file.highlightTimer);
                file.highlightTimer = setTimeout(() => syncIDEHighlight(file), 36);
            };
            editor.onkeydown = event => {
                if ((event.ctrlKey || event.metaKey) && ['s', 'f', 'r', 'g'].includes(event.key.toLowerCase())) {
                    event.preventDefault();
                    if (event.key.toLowerCase() === 's') saveIDEFileDraft(file);
                    if (event.key.toLowerCase() === 'r') saveIDEFileDraft(file, true);
                    if (event.key.toLowerCase() === 'f') { file.search.hidden = false; file.needle.focus(); }
                    if (event.key.toLowerCase() === 'g') { file.jump.hidden = false; file.lineInput.focus(); }
                } else if (event.key === 'Tab' && !event.shiftKey) {
                    event.preventDefault();
                    editor.setRangeText('    ', editor.selectionStart, editor.selectionEnd, 'end');
                    editor.oninput();
                }
            };
            resetIDEFile(file, msg);
            return file;
        }

        function createIDESearch(file) {
            const search = activityText(file.node, '', 'form');
            search.className = 'ide-toolbar';
            search.hidden = true;
            const needle = activityText(search, '', 'input');
            needle.className = 'form-control';
            needle.placeholder = ideLabels.search_text;
            needle.setAttribute('aria-label', ideLabels.search_text);
            const replacement = activityText(search, '', 'input');
            replacement.className = 'form-control';
            replacement.placeholder = ideLabels.replace_text;
            replacement.setAttribute('aria-label', ideLabels.replace_text);
            ideButton(search, ideLabels.previous, () => ideFind(file, true));
            ideButton(search, ideLabels.next, () => ideFind(file));
            ideButton(search, ideLabels.replace, () => {
                if (!needle.value) return;
                const { editor } = file;
                if (editor.value.slice(editor.selectionStart, editor.selectionEnd) !== needle.value && !ideFind(file)) return;
                editor.setRangeText(replacement.value, editor.selectionStart, editor.selectionEnd, 'end');
                editor.oninput();
            });
            ideButton(search, ideLabels.replace_all, () => {
                if (!needle.value) return;
                showIDEFileMode(file, 'source');
                setIDEDraft(file, file.draft.split(needle.value).join(replacement.value));
                file.editor.oninput();
            });
            ideButton(search, ideLabels.close, () => { search.hidden = true; });
            search.onsubmit = event => { event.preventDefault(); ideFind(file); };

            const jump = activityText(file.node, '', 'form');
            jump.className = 'ide-toolbar';
            jump.hidden = true;
            const lineInput = activityText(jump, '', 'input');
            lineInput.type = 'number';
            lineInput.className = 'form-control';
            lineInput.min = 1;
            lineInput.required = true;
            lineInput.placeholder = ideLabels.go_line;
            lineInput.setAttribute('aria-label', ideLabels.go_line);
            const go = activityText(jump, ideLabels.go_line, 'button');
            go.type = 'submit';
            ideButton(jump, ideLabels.close, () => { jump.hidden = true; });
            jump.onsubmit = event => {
                event.preventDefault();
                const lines = file.draft.split('\n');
                const index = Math.max(0, Math.min(lines.length - 1, lineInput.valueAsNumber - 1));
                const offset = index ? lines.slice(0, index).join('\n').length + 1 : 0;
                showIDEFileMode(file, 'source');
                selectIDEText(file, offset, offset);
            };
            Object.assign(file, { search, jump, lineInput, needle });
        }

        function selectIDEText(file, start, end) {
            file.editor.focus();
            file.editor.setSelectionRange(start, end);
            const before = file.editor.value.slice(0, start);
            const row = before.split('\n').length - 1;
            const lineHeight = parseFloat(getComputedStyle(file.editor).lineHeight);
            file.editor.scrollTop = Math.max(0, row * lineHeight - file.editor.clientHeight / 3);
            syncIDEEditorScroll(file);
        }

        function ideFind(file, backwards = false) {
            const query = file.needle.value;
            if (!query) return false;
            showIDEFileMode(file, 'source');
            const { editor } = file;
            let match;
            if (backwards) {
                match = editor.selectionStart > 0 ? editor.value.lastIndexOf(query, editor.selectionStart - 1) : -1;
                if (match < 0) match = editor.value.lastIndexOf(query);
            } else {
                match = editor.value.indexOf(query, editor.selectionEnd);
                if (match < 0) match = editor.value.indexOf(query);
            }
            if (match < 0) { ideNotice(ideLabels.no_match); return false; }
            ideNotice();
            selectIDEText(file, match, match + query.length);
            return true;
        }

        function showIDEFileMode(file, mode) {
            if (mode === 'csv') {
                file.csv ||= parseCSV(file.draft);
                if (!file.csv) { ideNotice(ideLabels.csv_invalid, true); return; }
                if (file.csv.rows.length > 10000 || ideCSVColumns(file.csv.rows) > 500) {
                    ideNotice(ideLabels.csv_large, true);
                    return;
                }
                renderIDEGrid(file);
            }
            file.mode = mode;
            file.stack.hidden = mode !== 'source';
            file.grid.hidden = mode !== 'csv';
            file.diff.hidden = mode !== 'diff';
            file.syntax.hidden = mode !== 'source';
            file.csvButton?.setAttribute('aria-pressed', String(mode === 'csv'));
            file.diffButton.setAttribute('aria-pressed', String(mode === 'diff'));
            if (mode === 'source') syncIDEHighlight(file);
            if (mode === 'diff') {
                file.diff.replaceChildren();
                const before = file.externalText ?? file.opened;
                if (file.draft.length + before.length > 160000) ideNotice(ideLabels.diff_large, true);
                else if (!appendDiff(file.diff, {path: file.path, before, after: file.draft}, true)) activityText(file.diff, ideLabels.no_changes);
            }
        }

        function ideCSVColumns(rows) {
            return rows.reduce((maximum, row) => Math.max(maximum, row.length), 1);
        }

        function commitIDEGrid(file) {
            setIDEDraft(file, encodeCSV(file.csv));
        }

        function editIDECsvStructure(file, action) {
            file.csvUndo.push(file.draft);
            if (file.csvUndo.length > 25) file.csvUndo.shift();
            file.csvRedo.length = 0;
            action();
            commitIDEGrid(file);
            renderIDEGrid(file);
        }

        function undoIDEGrid(file, redo = false) {
            const from = redo ? file.csvRedo : file.csvUndo;
            const to = redo ? file.csvUndo : file.csvRedo;
            if (!from.length) return;
            to.push(file.draft);
            const text = from.pop();
            file.csv = parseCSV(text);
            setIDEDraft(file, text);
            renderIDEGrid(file);
        }

        function renderIDEGrid(file) {
            const { rows } = file.csv;
            const grid = file.grid;
            grid.replaceChildren();
            const toolbar = activityText(grid, '');
            toolbar.className = 'ide-toolbar ide-csv-actions';
            const columns = ideCSVColumns(rows);
            const rowPageSize = 32, colPageSize = 12;
            file.csvPage = Math.max(0, Math.min(file.csvPage, Math.ceil(rows.length / rowPageSize) - 1));
            file.csvColumnPage = Math.max(0, Math.min(file.csvColumnPage, Math.ceil(columns / colPageSize) - 1));
            const rowStart = file.csvPage * rowPageSize, colStart = file.csvColumnPage * colPageSize;
            const rowEnd = Math.min(rows.length, rowStart + rowPageSize), colEnd = Math.min(columns, colStart + colPageSize);
            const pageControl = (text, disabled, action) => { ideButton(toolbar, text, action).disabled = disabled; };
            pageControl(ideLabels.prev_rows, !rowStart, () => { file.csvPage--; renderIDEGrid(file); });
            pageControl(ideLabels.next_rows, rowEnd === rows.length, () => { file.csvPage++; renderIDEGrid(file); });
            pageControl(ideLabels.prev_columns, !colStart, () => { file.csvColumnPage--; renderIDEGrid(file); });
            pageControl(ideLabels.next_columns, colEnd === columns, () => { file.csvColumnPage++; renderIDEGrid(file); });
            pageControl(ideLabels.add_row, rows.length >= 10000, () => editIDECsvStructure(file, () => {
                rows.push(Array(columns).fill(''));
                file.csvPage = Math.floor((rows.length - 1) / rowPageSize);
            }));
            pageControl(ideLabels.add_column, columns >= 500, () => editIDECsvStructure(file, () => {
                if (!rows.length) rows.push(['']);
                for (const row of rows) while (row.length <= columns) row.push('');
                file.csvColumnPage = Math.floor(columns / colPageSize);
            }));
            pageControl(ideLabels.undo, false, () => undoIDEGrid(file));
            pageControl(ideLabels.redo, false, () => undoIDEGrid(file, true));
            const table = activityText(grid, '', 'table');
            const header = activityText(activityText(table, '', 'thead'), '', 'tr');
            activityText(header, '#', 'th');
            for (let col = colStart; col < colEnd; col++) {
                const heading = activityText(header, '', 'th');
                heading.scope = 'col';
                const remove = ideButton(heading, String(col + 1) + ' ×', () => {
                    ideConfirmDiscard(ideLabels.remove_column, () => editIDECsvStructure(file, () => {
                        for (const row of rows) { row.splice(col, 1); if (!row.length) row.push(''); }
                    }));
                });
                remove.setAttribute('aria-label', formatMobileText(ideLabels.remove_column_number, { column: col + 1 }));
                remove.disabled = columns === 1 || rows.length === 0;
            }
            const body = activityText(table, '', 'tbody');
            for (let rowIndex = rowStart; rowIndex < rowEnd; rowIndex++) {
                const line = activityText(body, '', 'tr');
                const number = activityText(line, '', 'th');
                number.scope = 'row';
                const remove = ideButton(number, String(rowIndex + 1) + ' ×', () => {
                    ideConfirmDiscard(ideLabels.remove_row, () => editIDECsvStructure(file, () => rows.splice(rowIndex, 1)));
                });
                remove.setAttribute('aria-label', formatMobileText(ideLabels.remove_row_number, { row: rowIndex + 1 }));
                for (let col = colStart; col < colEnd; col++) {
                    const field = activityText(activityText(line, '', 'td'), '', 'textarea');
                    const row = rows[rowIndex];
                    field.rows = 2;
                    field.value = row[col] || '';
                    field.setAttribute('aria-label', formatMobileText(ideLabels.cell, { row: rowIndex + 1, column: col + 1 }));
                    let previous = '';
                    field.onfocus = () => { previous = file.draft; };
                    field.oninput = () => {
                        while (row.length < col) row.push('');
                        row[col] = field.value;
                        commitIDEGrid(file);
                    };
                    field.onchange = () => {
                        if (file.draft !== previous) {
                            file.csvUndo.push(previous);
                            if (file.csvUndo.length > 25) file.csvUndo.shift();
                            file.csvRedo.length = 0;
                        }
                    };
                }
            }
        }

        function saveIDEFileDraft(file, run = false) {
            if (file.pending) return;
            if (!file.dirty) { if (run) startIDEExecution(file); return; }
            const draft = file.draft;
            const text = file.lineEnding === '\r\n' ? draft.replace(/\n/g, '\r\n') : draft;
            file.pending = true;
            file.actions.forEach(button => { button.disabled = true; });
            ideNotice(ideLabels.saving);
            ideRequest('ide_save', { workspace: file.workspace, path: file.path, text, revision: file.revision }, msg => {
                file.pending = false;
                file.actions.forEach(button => { button.disabled = false; });
                if (!msg.ok) { if (ideActive === file) ideNotice(msg.error, true); return; }
                file.saved = draft;
                file.revision = msg.revision;
                file.externalText = null;
                file.externalRevision = null;
                file.language = msg.language;
                file.dirty = file.draft !== draft;
                renderIDETabs();
                if (ideActive === file) ideNotice(file.dirty ? ideLabels.changed_during_save : ideLabels.saved);
                if (run && !file.dirty && ideActive === file) startIDEExecution(file);
            });
        }

        setInterval(() => {
            const file = ideActive;
            if (ideRoot.hidden || document.hidden || file?.kind !== 'file' || file.node.parentElement !== ideBuffers ||
                ideBuffers.hidden || file.pending || file.checkingDisk || file.workspace !== ideWorkspace) return;
            file.checkingDisk = true;
            const checkedRevision = file.revision;
            ideRequest('ide_open', {workspace: file.workspace, path: file.path}, msg => {
                file.checkingDisk = false;
                if (ideActive !== file || ideRoot.hidden || ideBuffers.hidden || file.pending || file.revision !== checkedRevision) return;
                if (!msg.ok || msg.directory) {
                    if (!file.missingOnDisk) ideNotice(ideLabels.file_missing, true);
                    file.missingOnDisk = true;
                    return;
                }
                file.missingOnDisk = false;
                if (msg.revision === file.revision) {
                    file.externalText = null;
                    file.externalRevision = null;
                } else if (msg.revision !== file.externalRevision) {
                    file.externalText = msg.text.replace(/\r\n/g, '\n');
                    file.externalRevision = msg.revision;
                    if (file.mode === 'diff') showIDEFileMode(file, 'diff');
                    ideNotice(ideLabels.disk_changed, true);
                }
            });
        }, 3500);

        function startIDEExecution(file) {
            if (!file.language) { ideNotice(ideLabels.no_runner, true); return; }
            if (!window.Terminal || !window.FitAddon) { ideNotice(ideLabels.run_failed, true); return; }
            if (ideExecutions.size >= 12) { ideNotice(ideLabels.tab_limit, true); return; }
            const key = 'ide-' + Date.now() + '-' + (++ideRequestSequence);
            const node = activityText(ideRuns, '');
            node.className = 'ide-run';
            const toolbar = activityText(node, '');
            toolbar.className = 'ide-toolbar';
            const tab = { kind: 'run', node, key, workspace: file.workspace, path: file.path,
                starting: true, running: false, stopped: false };
            ideExecutions.set(key, tab);
            ideButton(toolbar, ideLabels.editor, () => {
                const editor = ideFiles.get(file.key);
                if (editor) activateIDETab(editor);
                else openMobileIDE(file.path);
            });
            tab.stop = ideButton(toolbar, ideLabels.stop, () => {
                tab.stopped = true;
                tab.stop.disabled = true;
                ideRequest('ide_stop', { session_id: key }, msg => {
                    if (!msg.ok && msg.code !== 'terminal_session_closed') ideNotice(msg.error, true);
                });
            });
            tab.stop.disabled = true;
            ideButton(toolbar, ideLabels.rerun, () => {
                const editor = ideFiles.get(file.key);
                if (!editor) { openMobileIDE(file.path); return; }
                activateIDETab(editor);
                saveIDEFileDraft(editor, true);
            });
            const signal = activityText(toolbar, ideLabels.starting, 'span');
            signal.setAttribute('role', 'status');
            tab.signal = signal;
            const terminalNode = activityText(node, '');
            terminalNode.className = 'ide-run-terminal';
            tab.term = new window.Terminal({
                fontFamily: 'monospace', fontSize: 13, scrollback: 3000, cursorBlink: true,
                theme: { background: '#10151c', foreground: '#e6edf3', cursor: '#4adbd0' },
            });
            tab.fit = new window.FitAddon.FitAddon();
            tab.term.loadAddon(tab.fit);
            tab.term.options.linkHandler = { activate() {} };
            const write = text => {
                if (!tab.running) return;
                const chars = Array.from(text);
                for (let i = 0; i < chars.length; i += 8192) {
                    ideRequest('ide_write', { session_id: key, text: chars.slice(i, i + 8192).join('') });
                }
            };
            tab.term.onData(write);
            tab.term.onBinary(data => {
                if (tab.running) ideRequest('ide_write', { session_id: key, data: btoa(data) });
            });
            tab.term.onResize(({ cols, rows }) => {
                if (tab.running && cols >= 2 && rows >= 2 && cols <= 500 && rows <= 300) {
                    ideRequest('ide_resize', { session_id: key, cols, rows });
                }
            });
            ideButton(toolbar, ideLabels.interrupt, () => { write('\x03'); tab.term.focus(); });
            ideButton(toolbar, ideLabels.eof, () => { write('\x04'); tab.term.focus(); });
            ideButton(toolbar, ideLabels.clear, () => tab.term.clear());
            activateIDETab(tab);
            tab.term.open(terminalNode);
            tab.observer = new ResizeObserver(() => {
                if (ideActive === tab && !ideRoot.hidden && !ideRuns.hidden && terminalNode.clientWidth && terminalNode.clientHeight) tab.fit.fit();
            });
            tab.observer.observe(terminalNode);
            tab.fit.fit();
            ideNotice();
            tab.pending = true;
            ideRequest('ide_run', {
                session_id: key, path: file.path, workspace: file.workspace, revision: file.revision,
                cols: Math.min(500, Math.max(2, tab.term.cols)), rows: Math.min(300, Math.max(2, tab.term.rows)),
            }, msg => {
                tab.pending = false;
                if (!msg.ok) {
                    tab.starting = tab.running = false;
                    tab.stop.disabled = true;
                    signal.textContent = msg.error;
                }
            });
        }

        function receiveIDETerminal(msg) {
            if (!msg.session_id?.startsWith('ide-')) return false;
            const tab = ideExecutions.get(msg.session_id);
            if (!tab) return true;
            if (msg.type === 'terminal_started') {
                tab.starting = false;
                tab.running = true;
                tab.stop.disabled = false;
                tab.signal.textContent = ideLabels.running;
            } else if (msg.type === 'terminal_output') {
                try { tab.term.write(Uint8Array.from(atob(msg.data), character => character.charCodeAt(0))); }
                catch (_) {}
            } else if (msg.type === 'terminal_exited') {
                tab.running = false;
                tab.stop.disabled = true;
                tab.signal.textContent = tab.stopped ? ideLabels.stopped : msg.ok ? ideLabels.finished : ideLabels.exit_unsuccessful;
            }
            return true;
        }

        const ideRunLanguage = document.getElementById('ide-run-language');
        const ideExecutable = document.getElementById('ide-executable');
        const ideFlags = document.getElementById('ide-flags');
        function showIDERunner(language) {
            const runner = ideRunners?.[language];
            if (!runner) return;
            ideExecutable.value = runner.executable;
            ideFlags.value = runner.flags;
        }
        ideRunLanguage.onchange = () => showIDERunner(ideRunLanguage.value);

        function setIDERunners(runners, selected) {
            ideRunners = runners;
            const languages = Object.keys(ideRunners).sort();
            ideRunLanguage.replaceChildren(...languages.map(language => new Option(language, language)));
            ideRunLanguage.value = languages.includes(selected) ? selected : languages[0];
            showIDERunner(ideRunLanguage.value);
        }

        function openIDERunSettings(language = '') {
            const selected = (language || ideActive?.language || ideRunLanguage.value).trim().toLowerCase();
            ++ideOpenSequence;
            closeModals();
            toggleDrawer(false);
            showIDEPanel(ideSettingsForm);
            ideNotice();
            ideRequest('ide_get_settings', {}, msg => {
                if (ideSettingsForm.hidden || ideRoot.hidden) return;
                if (!msg.ok) { ideNotice(msg.error, true); return; }
                setIDERunners(msg.runners, selected);
            });
        }

        let requestingIDERunners = false;
        function ideRunnerSuggestions(prefix, argument) {
            if (!ideRunners && !requestingIDERunners) {
                requestingIDERunners = true;
                ideRequest('ide_get_settings', {}, msg => {
                    requestingIDERunners = false;
                    if (!msg.ok) return;
                    ideRunners = msg.runners;
                    if (chatInput.value.trimStart().startsWith('/runsettings ')) renderSuggestions(slashSuggestions(chatInput.value));
                });
            }
            return choices(prefix, argument, Object.keys(ideRunners || {}).sort().map(language => [language, '']));
        }

        function saveIDERunner(reset = false) {
            const name = ideRunLanguage.value;
            if (!name) return;
            ideRequest('ide_save_settings', { name, operation: reset ? 'reset' : '',
                settings: { executable: ideExecutable.value, flags: ideFlags.value } }, msg => {
                if (!msg.ok) { ideNotice(msg.error, true); return; }
                setIDERunners(msg.runners, name);
                ideNotice(ideLabels.settings_saved);
            });
        }

        document.getElementById('ide-settings').onclick = () => openIDERunSettings();
        document.getElementById('ide-reset-runner').onclick = () => saveIDERunner(true);
        document.getElementById('ide-close-settings').onclick = () => {
            if (ideActive) activateIDETab(ideActive);
            else openMobileIDE(ideDirectory.get(ideWorkspace)?.path || '');
        };
        ideSettingsForm.onsubmit = event => { event.preventDefault(); saveIDERunner(); };

        ideRoot.addEventListener('keydown', event => {
            if (event.key === 'Escape') {
                event.preventDefault();
                handleIDEBack();
            } else if ((event.ctrlKey || event.metaKey) && event.key === 'Tab') {
                const tabs = [...ideFiles.values(), ...ideExecutions.values()].filter(tab => tab.workspace === ideWorkspace);
                if (!tabs.length) return;
                event.preventDefault();
                const active = tabs.indexOf(ideActive);
                const delta = event.shiftKey ? -1 : 1;
                activateIDETab(tabs[active < 0 ? 0 : (active + delta + tabs.length) % tabs.length]);
            }
        });
`;
