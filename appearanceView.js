import fedliteThemes from './bridge/theme-palettes.json';
import { htmlText, scriptTextMap } from './uiText';

export const appearanceMarkup = () => `
    <div id="appearance-modal" class="modal-overlay">
        <div class="modal-dialog" role="dialog" aria-modal="true" aria-labelledby="appearance-title">
            <h2 id="appearance-title">${htmlText('mobile_appearance_title')}</h2>
            <div class="appearance-tabs">
                <button type="button" data-appearance-tab="themes" aria-pressed="true">${htmlText('mobile_appearance_themes')}</button>
                <button type="button" data-appearance-tab="fonts" aria-pressed="false">${htmlText('mobile_appearance_fonts')}</button>
                <button type="button" data-appearance-tab="custom" aria-pressed="false">${htmlText('mobile_appearance_custom')}</button>
            </div>
            <div class="modal-body">
                <div data-appearance-panel="themes">
                    <input id="appearance-filter" type="search" class="form-control" aria-label="${htmlText('mobile_appearance_search')}" placeholder="${htmlText('mobile_appearance_search')}">
                    <div id="appearance-list"></div>
                </div>
                <div data-appearance-panel="fonts" hidden>
                    <label for="appearance-header">${htmlText('mobile_appearance_header_font')}</label>
                    <input id="appearance-header" list="appearance-font-list" class="form-control" maxlength="80" autocomplete="off">
                    <label for="appearance-body">${htmlText('mobile_appearance_body_font')}</label>
                    <input id="appearance-body" list="appearance-font-list" class="form-control" maxlength="80" autocomplete="off">
                    <label for="appearance-code">${htmlText('mobile_appearance_code_font')}</label>
                    <input id="appearance-code" list="appearance-code-font-list" class="form-control" maxlength="80" autocomplete="off">
                    <datalist id="appearance-font-list"></datalist>
                    <datalist id="appearance-code-font-list"></datalist>
                    <p class="appearance-hint">${htmlText('mobile_appearance_font_hint')}</p>
                    <div class="appearance-font-sample">
                        <strong>${htmlText('mobile_appearance_header_font')}</strong>
                        <span>${htmlText('mobile_appearance_body_font')}</span>
                        <code>${htmlText('mobile_appearance_code_font')}</code>
                    </div>
                </div>
                <div data-appearance-panel="custom" hidden>
                    <label for="appearance-custom-select">${htmlText('mobile_appearance_custom')}</label>
                    <select id="appearance-custom-select" class="form-control"></select>
                    <label for="appearance-custom-name">${htmlText('mobile_appearance_theme_name')}</label>
                    <input id="appearance-custom-name" class="form-control" maxlength="80" autocomplete="off" autocapitalize="off" spellcheck="false">
                    <label for="appearance-custom-json">${htmlText('mobile_appearance_theme_json')}</label>
                    <textarea id="appearance-custom-json" class="form-control" rows="7" autocomplete="off" autocapitalize="off" spellcheck="false"></textarea>
                </div>
            </div>
            <p id="appearance-notice" role="status" hidden></p>
            <div class="modal-actions">
                <button type="button" id="appearance-preview" class="modal-btn btn-secondary" hidden>${htmlText('mobile_appearance_preview')}</button>
                <button type="button" id="appearance-apply" class="modal-btn btn-primary">${htmlText('mobile_appearance_apply')}</button>
                <button type="button" id="appearance-close" class="modal-btn btn-secondary">${htmlText('mobile_cancel')}</button>
            </div>
        </div>
    </div>`;

export const appearanceStyles = `
    #appearance-modal [hidden] { display: none !important; }
    #appearance-modal .modal-dialog { display: flex; flex-direction: column; max-height: min(83dvh, 44rem); }
    #appearance-modal .modal-body { flex: 1 1 auto; min-height: 0; overflow: auto; }
    .appearance-tabs { display: flex; gap: .35rem; overflow: auto; padding-block: .25rem; }
    .appearance-tabs button, .appearance-theme {
        font: inherit; text-align: start; color: var(--text-main); background: transparent; border: 1px solid transparent;
        min-height: 2.65rem; border-radius: .45rem; padding: .2rem .55rem;
    }
    .appearance-tabs button { white-space: nowrap; }
    .appearance-tabs [aria-pressed="true"], .appearance-theme[aria-pressed="true"] {
        color: var(--brand-teal); background: var(--bg-card); border-color: var(--border-focus);
    }
    #appearance-list { display: flex; flex-direction: column; gap: .12rem; }
    .appearance-theme { display: flex; align-items: center; justify-content: space-between; gap: .45rem; min-width: 0; }
    .appearance-theme > span:first-child { overflow: hidden; text-overflow: ellipsis; }
    .appearance-swatches { display: flex; flex: 0 0 auto; gap: 3px; }
    .appearance-swatches > span { width: .8rem; height: .8rem; border: 1px solid var(--border-subtle); border-radius: 50%; }
    .appearance-hint, #appearance-notice { color: var(--text-muted); font-size: .8rem; margin: .45rem 0; }
    #appearance-notice[data-error="true"] { color: var(--brand-red); }
    #appearance-custom-json { font-family: var(--font-mono); }
    .appearance-font-sample { display: grid; gap: .4rem; padding: .7rem; background: var(--code-block-bg); border-radius: .45rem; }
    .appearance-font-sample strong, .modal-dialog h2 { font-family: var(--font-display); }
    .appearance-font-sample code { font-family: var(--font-mono); }
    .chat-bubble :is(h1,h2,h3,h4,h5,h6), .chat-bubble .message-header, #mobile-ide > header strong {
        font-family: var(--font-display);
    }
    .hljs :is(.hljs-keyword,.hljs-selector-tag,.hljs-literal,.hljs-meta) { color: var(--theme-keyword); }
    .hljs :is(.hljs-title,.hljs-section,.hljs-name,.hljs-function) { color: var(--brand-primary); }
    .hljs :is(.hljs-tag,.hljs-attr,.hljs-property,.hljs-variable,.hljs-type,.hljs-built_in) { color: var(--theme-secondary); }
    .hljs :is(.hljs-number,.hljs-symbol,.hljs-bullet) { color: var(--brand-orange); }
    .hljs :is(.hljs-string,.hljs-regexp,.hljs-addition) { color: var(--brand-green); }
    .hljs :is(.hljs-comment,.hljs-quote) { color: var(--text-muted); }
    .hljs :is(.hljs-deletion,.hljs-selector-id) { color: var(--brand-red); }
    .hljs { color: var(--text-main); background: var(--code-block-bg); }
    .diff-line[data-kind="+"] { background: var(--theme-insert-bg); }
    .diff-line[data-kind="-"] { background: var(--theme-delete-bg); }
`;

export const appearanceView = () => String.raw`
        const appearanceCatalog = ${JSON.stringify(fedliteThemes.palettes)};
        const appearanceText = ${scriptTextMap('mobile_appearance_')};
        const appearanceFields = ['header', 'body', 'code'];
        const appearanceDefaultFonts = { header: 'Michroma', body: 'Space Grotesk', code: 'Space Mono' };
        const appearanceFontVariables = ['--font-display', '--font-sans', '--font-mono'];
        const appearanceFontFallbacks = ['sans-serif', 'system-ui, sans-serif', 'monospace'];
        const appearanceFontPattern = /^[\p{L}\p{N}][\p{L}\p{M}\p{N} .-]{0,79}$/u;
        const appearanceForm = document.getElementById('appearance-modal');
        const appearanceList = document.getElementById('appearance-list');
        const appearanceFilter = document.getElementById('appearance-filter');
        const appearanceCustomName = document.getElementById('appearance-custom-name');
        const appearanceCustomJSON = document.getElementById('appearance-custom-json');
        const appearanceCustomSelect = document.getElementById('appearance-custom-select');
        const appearanceApplyButton = document.getElementById('appearance-apply');
        const appearancePreviewButton = document.getElementById('appearance-preview');
        let appearanceTeam = '';
        let appearanceEpoch = 0;
        let appearanceSequence = 0;
        const appearancePending = new Map();
        let appearanceCustom = {};
        let appearanceInvalid = [];
        let appearanceTab = 'themes';
        let savedThemeName = 'tokyo-night';
        let previewThemeName = savedThemeName;
        let savedAppearanceFonts = {};
        let activeAppearancePalette = appearanceCatalog['tokyo-night'];
        let activeCodeFont = "'Space Mono', monospace";
        const appearanceLoadedFonts = new Set(Object.values(appearanceDefaultFonts));

        function appearanceBlend(first, second, ratio) {
            return '#' + [1, 3, 5].map(index => Math.round(
                parseInt(first.slice(index, index + 2), 16) * (1 - ratio) +
                parseInt(second.slice(index, index + 2), 16) * ratio
            ).toString(16).padStart(2, '0')).join('');
        }

        function appearanceLuminance(color) {
            return [1, 3, 5].reduce((sum, index, channel) => {
                const value = parseInt(color.slice(index, index + 2), 16) / 255;
                return sum + [0.2126, 0.7152, 0.0722][channel] *
                    (value <= .04045 ? value / 12.92 : ((value + .055) / 1.055) ** 2.4);
            }, 0);
        }

        function customAppearancePalette(spec) {
            const { background: bg, foreground: fg, accent } = spec || {};
            const primary = spec?.primary || accent;
            const secondary = spec?.secondary || accent;
            const hex = /^#[a-f0-9]{6}$/i;
            if (![bg, fg, accent, primary, secondary].every(value => typeof value === 'string' && hex.test(value)) ||
                bg.toLowerCase() === fg.toLowerCase()) return null;
            const light = appearanceLuminance(bg) > appearanceLuminance(fg);
            const [red, orange, yellow, green] = light ? ['#a5263d', '#934000', '#796020', '#376521'] :
                ['#f7768e', '#ff9e64', '#e0af68', '#9ece6a'];
            const surface = appearanceBlend(bg, fg, .08), hover = appearanceBlend(bg, fg, .17);
            return [bg, surface, appearanceBlend(surface, hover, .5), hover, appearanceBlend(bg, fg, .32),
                fg, appearanceBlend(bg, fg, .72), appearanceBlend(bg, fg, .6), accent, primary, secondary, secondary,
                red, yellow, orange, green, bg, appearanceBlend(bg, green, .14), appearanceBlend(bg, red, .14)];
        }

        function appearanceThemeNames() {
            return [...new Set([...Object.keys(appearanceCatalog), ...Object.keys(appearanceCustom)])].sort();
        }

        function appearancePalette(name) {
            return customAppearancePalette(Object.hasOwn(appearanceCustom, name) ? appearanceCustom[name] : null) ||
                (Object.hasOwn(appearanceCatalog, name) ? appearanceCatalog[name] : null);
        }

        function appearanceOpen() { return appearanceForm.style.display === 'flex'; }

        function requestAppearance(action, fields = {}, respond) {
            const value = String(++appearanceSequence);
            if (respond) appearancePending.set(value, respond);
            sendToBridge({ action: 'appearance_' + action, path: appearanceTeam, value, ...fields });
        }

        function receiveAppearance(msg) {
            const respond = appearancePending.get(msg.value);
            appearancePending.delete(msg.value);
            respond?.(msg);
        }

        function updateAppearanceTeam(team) {
            if (!team || team === appearanceTeam) return;
            appearanceTeam = team;
            appearanceEpoch++;
            appearancePending.clear();
            appearanceApplyButton.disabled = false;
            refreshAppearance(true);
        }

        function refreshAppearance(resetPreview = false) {
            const epoch = appearanceEpoch;
            requestAppearance('get', {}, message => {
                if (appearanceEpoch !== epoch) return;
                if (!message.ok) { showAppearanceNotice(message.error, true); return; }
                loadAppearancePreferences(message);
                if (resetPreview || !appearanceOpen()) restoreAppearance();
                if (appearanceOpen()) refreshAppearancePicker();
            });
        }

        function loadAppearancePreferences(message) {
            appearanceCustom = message.custom || {};
            appearanceInvalid = message.invalid || [];
            savedThemeName = message.theme || 'tokyo-night';
            savedAppearanceFonts = message.fonts || {};
        }

        function restoreAppearance() {
            previewThemeName = savedThemeName;
            applyAppearance(appearancePalette(savedThemeName) || appearanceCatalog['charmtone-panther'], savedAppearanceFonts);
        }

        function appearanceTerminalTheme() {
            const [bg, , , hover, , fg, muted, , accent, primary, secondary, , red, yellow, , green] = activeAppearancePalette;
            return {
                background: bg, foreground: fg, cursor: accent, cursorAccent: bg, selectionBackground: hover,
                black: bg, red, green, yellow, blue: primary, magenta: secondary, cyan: accent, white: fg,
                brightBlack: muted, brightRed: red, brightGreen: green, brightYellow: yellow, brightBlue: primary,
                brightMagenta: secondary, brightCyan: accent, brightWhite: fg,
            };
        }

        function applyAppearance(palette, fonts) {
            activeAppearancePalette = palette;
            const [bg, surface, card, hover, border, fg, muted, dim, accent, primary, secondary, keyword,
                error, warning, attention, success, onPrimary, insert, remove] = palette;
            const light = appearanceLuminance(bg) > appearanceLuminance(fg);
            const root = document.documentElement;
            root.dataset.theme = light ? 'light' : 'dark';
            const colors = {
                '--bg-base': bg, '--bg-surface': surface, '--bg-card': card, '--bg-hover': hover,
                '--border-subtle': border, '--border-focus': primary, '--text-main': fg, '--text-muted': muted,
                '--text-dim': dim, '--user-bubble-bg': card, '--code-block-bg': bg, '--brand-primary': primary,
                '--brand-teal': accent, '--brand-green': success, '--brand-yellow': warning, '--brand-orange': attention,
                '--brand-red': error, '--theme-secondary': secondary, '--theme-keyword': keyword,
                '--theme-on-primary': onPrimary, '--theme-insert-bg': insert, '--theme-delete-bg': remove,
            };
            for (const [property, value] of Object.entries(colors)) root.style.setProperty(property, value);
            const stacks = appearanceFields.map((field, index) => {
                const choice = fonts[field]?.trim();
                const family = choice && appearanceFontPattern.test(choice) ? choice : appearanceDefaultFonts[field];
                if (!appearanceLoadedFonts.has(family)) {
                    appearanceLoadedFonts.add(family);
                    const link = document.createElement('link');
                    link.rel = 'stylesheet';
                    link.href = 'https://fonts.googleapis.com/css2?family=' + encodeURIComponent(family) + '&display=swap';
                    link.onload = () => document.fonts?.ready.then(refitAppearanceTerminals);
                    link.onerror = () => { link.remove(); appearanceLoadedFonts.delete(family); };
                    document.head.appendChild(link);
                }
                const stack = JSON.stringify(family) + ', ' + appearanceFontFallbacks[index];
                root.style.setProperty(appearanceFontVariables[index], stack);
                return stack;
            });
            activeCodeFont = stacks[2];
            updateAppearanceTerminals();
            window.ReactNativeWebView?.postMessage(JSON.stringify({ type: '_appearance_surface', background: bg, light }));
        }

        function refitAppearanceTerminals() {
            if (shell && !terminalPanel.hidden) fitTerminal();
            if (ideActive?.kind === 'run' && !ideRoot.hidden) ideActive.fit.fit();
            if (ideActive?.mode === 'source') syncIDEEditorScroll(ideActive);
        }

        function updateAppearanceTerminals() {
            const theme = appearanceTerminalTheme();
            for (const terminal of [shell, ...Array.from(ideExecutions.values(), tab => tab.term)]) {
                if (terminal) {
                    terminal.options.theme = theme;
                    terminal.options.fontFamily = activeCodeFont;
                }
            }
            requestAnimationFrame(refitAppearanceTerminals);
        }

        function showAppearanceNotice(text = '', error = false) {
            const notice = document.getElementById('appearance-notice');
            notice.textContent = text;
            notice.hidden = !text;
            notice.dataset.error = String(error);
            if (text && !appearanceOpen()) showNotice(text, error);
        }

        function readAppearanceInputs() {
            return Object.fromEntries(appearanceFields.map(field =>
                [field, document.getElementById('appearance-' + field).value.trim()]));
        }

        function showAppearanceFonts(fonts) {
            for (const field of appearanceFields) {
                const input = document.getElementById('appearance-' + field);
                input.value = fonts[field] || '';
                input.placeholder = appearanceDefaultFonts[field];
            }
        }

        function fillAppearanceThemes(reveal = false) {
            const search = appearanceFilter.value.toLowerCase().trim().split(/\s+/).filter(Boolean);
            const position = appearanceList.closest('.modal-body').scrollTop;
            appearanceList.replaceChildren();
            const names = appearanceThemeNames().filter(name => search.every(term => name.includes(term)));
            if (!names.length) activityText(appearanceList, appearanceText.no_themes, 'p');
            for (const name of names) {
                const button = activityText(appearanceList, '', 'button');
                button.type = 'button';
                button.className = 'appearance-theme';
                button.setAttribute('aria-pressed', String(name === previewThemeName));
                activityText(button, name, 'span');
                const swatches = activityText(button, '', 'span');
                swatches.className = 'appearance-swatches';
                swatches.setAttribute('aria-hidden', 'true');
                const palette = appearancePalette(name);
                for (const index of [0, 5, 8, 9, 10]) {
                    const swatch = activityText(swatches, '', 'span');
                    swatch.style.backgroundColor = palette[index];
                }
                button.onclick = () => {
                    appearanceList.querySelector('[aria-pressed="true"]')?.setAttribute('aria-pressed', 'false');
                    button.setAttribute('aria-pressed', 'true');
                    previewThemeName = name;
                    showAppearanceNotice();
                    applyAppearance(palette, savedAppearanceFonts);
                };
            }
            appearanceList.closest('.modal-body').scrollTop = position;
            if (reveal) appearanceList.querySelector('[aria-pressed="true"]')?.scrollIntoView({ block: 'nearest' });
        }

        function setCustomAppearanceEditor(name = '') {
            const spec = Object.hasOwn(appearanceCustom, name) ? appearanceCustom[name] : null;
            const [background, , , , , foreground, , , accent, primary, secondary] = activeAppearancePalette;
            appearanceCustomName.value = name;
            appearanceCustomJSON.value = JSON.stringify(spec || { background, foreground, accent, primary, secondary }, null, 2);
        }

        function refreshAppearancePicker() {
            appearanceCustomSelect.replaceChildren(new Option(appearanceText.new_theme, ''));
            for (const name of Object.keys(appearanceCustom).sort()) appearanceCustomSelect.add(new Option(name, name));
            if (appearanceTab === 'themes') fillAppearanceThemes(true);
            if (appearanceTab === 'fonts') showAppearanceFonts(savedAppearanceFonts);
            if (appearanceInvalid.length && appearanceTab === 'themes') {
                showAppearanceNotice(formatMobileText(appearanceText.invalid_files, { names: appearanceInvalid.join(', ') }), true);
            }
        }

        function selectAppearanceTab(tab) {
            restoreAppearance();
            appearanceTab = tab;
            for (const button of appearanceForm.querySelectorAll('[data-appearance-tab]')) {
                button.setAttribute('aria-pressed', String(button.dataset.appearanceTab === tab));
            }
            for (const panel of appearanceForm.querySelectorAll('[data-appearance-panel]')) panel.hidden = panel.dataset.appearancePanel !== tab;
            appearanceApplyButton.textContent = tab === 'custom' ? appearanceText.save_custom : appearanceText.apply;
            appearancePreviewButton.hidden = tab !== 'custom';
            showAppearanceNotice();
            refreshAppearancePicker();
            if (tab === 'custom') setCustomAppearanceEditor();
        }

        function openAppearance(tab = 'themes') {
            closeModals();
            chatInput.blur();
            appearanceForm.style.display = 'flex';
            window.ReactNativeWebView?.postMessage(JSON.stringify({ type: '_appearance_visibility', visible: true }));
            appearanceFilter.value = '';
            selectAppearanceTab(tab);
            if (tab !== 'fonts') refreshAppearance();
        }

        function closeAppearance() {
            if (!appearanceOpen()) return;
            appearanceForm.style.display = 'none';
            window.ReactNativeWebView?.postMessage(JSON.stringify({ type: '_appearance_visibility', visible: false }));
            restoreAppearance();
        }

        function saveAppearance(action, fields, done) {
            const epoch = appearanceEpoch;
            appearanceApplyButton.disabled = true;
            requestAppearance(action, fields, message => {
                if (epoch !== appearanceEpoch) return;
                appearanceApplyButton.disabled = false;
                if (!message.ok) { showAppearanceNotice(message.error, true); return; }
                loadAppearancePreferences(message);
                restoreAppearance();
                if (done) done();
                if (appearanceOpen()) refreshAppearancePicker();
                showAppearanceNotice(appearanceText.saved);
            });
        }

        function setAppearanceTheme(name = '') {
            name = name.trim().toLowerCase();
            if (!name) { openAppearance(); return; }
            if (name === 'light' || name === 'dark') name = 'default-' + name;
            saveAppearance('set_theme', { name });
        }

        function previewCustomAppearance() {
            let spec;
            try { spec = JSON.parse(appearanceCustomJSON.value); } catch (_) {}
            const palette = customAppearancePalette(spec);
            if (!palette) { showAppearanceNotice(appearanceText.invalid_theme, true); return null; }
            applyAppearance(palette, savedAppearanceFonts);
            showAppearanceNotice();
            return spec;
        }

        const fontSuggestions = ['Atkinson Hyperlegible Next', 'DM Sans', 'Geist', 'IBM Plex Sans', 'Instrument Sans',
            'Inter', 'Michroma', 'Noto Sans', 'Noto Sans Bengali', 'Noto Sans Devanagari', 'Roboto', 'Space Grotesk'];
        const codeSuggestions = ['Cousine', 'Fira Code', 'Geist Mono', 'IBM Plex Mono', 'JetBrains Mono',
            'Roboto Mono', 'Source Code Pro', 'Space Mono'];
        for (const [id, names] of [['appearance-font-list', fontSuggestions], ['appearance-code-font-list', codeSuggestions]]) {
            const list = document.getElementById(id);
            for (const font of names) list.appendChild(new Option(font, font));
        }
        for (const button of appearanceForm.querySelectorAll('[data-appearance-tab]')) {
            button.onclick = () => selectAppearanceTab(button.dataset.appearanceTab);
        }
        for (const field of appearanceFields) {
            document.getElementById('appearance-' + field).onchange = () =>
                applyAppearance(activeAppearancePalette, readAppearanceInputs());
        }
        appearanceFilter.oninput = () => fillAppearanceThemes();
        appearanceCustomSelect.onchange = () => setCustomAppearanceEditor(appearanceCustomSelect.value);
        appearancePreviewButton.onclick = previewCustomAppearance;
        appearanceApplyButton.onclick = () => {
            if (appearanceTab === 'fonts') saveAppearance('set_fonts', { settings: readAppearanceInputs() });
            else if (appearanceTab === 'custom') {
                const spec = previewCustomAppearance();
                if (spec) saveAppearance('save_custom', { name: appearanceCustomName.value, text: JSON.stringify(spec) }, () => {
                    const name = appearanceCustomName.value.trim().toLowerCase();
                    selectAppearanceTab('themes');
                    appearanceFilter.value = name;
                    fillAppearanceThemes();
                    appearanceList.querySelector('.appearance-theme')?.click();
                });
            } else setAppearanceTheme(previewThemeName);
        };
        document.getElementById('appearance-close').onclick = closeAppearance;
        appearanceForm.onclick = event => { if (event.target === appearanceForm) closeAppearance(); };
        appearanceForm.addEventListener('keydown', event => { if (event.key === 'Escape') closeAppearance(); });
        document.getElementById('btn-theme-toggle').onclick = () => openAppearance();
        restoreAppearance();
`;
