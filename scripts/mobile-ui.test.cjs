const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const test = require('node:test');
const vm = require('node:vm');
const { parseCatalog } = require('./parseCatalog');

const root = path.join(__dirname, '..');
const read = name => fs.readFileSync(path.join(root, name), 'utf8');
const catalog = parseCatalog(read('assets/ui_text_mobile.csv'));
const fedliteThemes = JSON.parse(read('bridge/theme-palettes.json'));
const tick = () => new Promise(resolve => setImmediate(resolve));

function surface(...modules) {
    const context = vm.createContext({ catalog, fedliteThemes, assert });
    for (const name of ['uiText', 'chatMediaViewer', ...modules]) {
        const source = read(name + '.js').replace(/^import .*;\n/gm, '').replace(/^export /gm, '');
        vm.runInContext(source, context);
    }
    vm.runInContext(`
        class Element {
            constructor() {
                this.children = [];
                this.dataset = {};
                this.value = '';
                this.style = { setProperty(key, value) { this[key] = value; } };
                this.attributes = {};
                this.events = {};
                const classes = new Set();
                this.classList = {
                    toggle(name, enabled) { if (enabled) classes.add(name); else classes.delete(name); },
                    contains(name) { return classes.has(name); },
                    remove(name) { classes.delete(name); },
                };
                this.isConnected = true;
            }
            setAttribute(key, value) { this.attributes[key] = value; }
            appendChild(child) { child.parentElement = this; this.children.push(child); return child; }
            insertBefore(node, reference) {
                this.children = this.children.filter(child => child !== node);
                this.children.splice(this.children.indexOf(reference), 0, node);
                node.parentElement = this;
            }
            get childElementCount() { return this.children.length; }
            replaceChildren(...children) { this.children = children; }
            querySelector(selector) {
                if (selector === 'img') return this.children.find(node => node.tag === 'img');
                return this.children.find(node => node.attributes?.['aria-pressed'] === 'true');
            }
            querySelectorAll() { return []; }
            closest() { return scrollBody; }
            add(child) { this.appendChild(child); }
            addEventListener(type, handler) { (this.events[type] ||= []).push(handler); }
            dispatch(type, properties) { for (const fn of this.events[type] || []) fn({ type, ...properties }); }
            focus() {}
            remove() { this.parentElement.children = this.parentElement.children.filter(node => node !== this); }
            blur() {}
            getBoundingClientRect() { return { top: 10, bottom: 100, left: 120, width: 55, height: 90 }; }
        }
        const nodes = new Map(), scrollBody = new Element(), requests = [], notifications = [], animations = [];
        const document = {
            documentElement: new Element(), head: new Element(), body: new Element(), createElement: tag => Object.assign(new Element(), { tag }),
            getElementById(id) { if (!nodes.has(id)) nodes.set(id, new Element()); return nodes.get(id); },
            startViewTransition(change) { animations.push('circle'); change(); },
            fonts: { load() { return Promise.resolve(); }, add(face) { notifications.push(face.family); } },
        };
        const window = { innerWidth: 360, innerHeight: 760, ReactNativeWebView: {
            postMessage(raw) { notifications.push(JSON.parse(raw)); },
        }};
        const appWebView = window.ReactNativeWebView;
        const localStorage = new Map();
        localStorage.getItem = localStorage.get.bind(localStorage);
        localStorage.setItem = localStorage.set.bind(localStorage);
        const chatInput = { blur() {} }, chatContainer = new Element();
        const requestAnimationFrame = () => {}, cancelAnimationFrame = () => {};
        const timers = new Map();
        let timerSequence = 0;
        const setTimeout = (fn, ms) => { timers.set(++timerSequence, Object.assign(fn, { ms })); return timerSequence; };
        const clearTimeout = id => { timers.delete(id); };
        const setInterval = setTimeout;
        const sendUIHaptic = hold => notifications.push({ hold });
        const sendToBridge = request => requests.push(request), showNotice = message => notifications.push(message);
        const closeModals = () => closeAppearance(), hideWelcomeHero = () => {};
        const activityText = (parent, text) => { const element = new Element(); element.textContent = text; return parent.appendChild(element); };
        const formatMobileText = (template, replacements) =>
            Object.entries(replacements).reduce((text, [name, value]) => text.replace('{' + name + '}', value), template);
        const Option = class { constructor(text, value) { this.textContent = text; this.value = value; } };
        const FontFace = class { constructor(family, source) { this.family = family; this.source = source; } load() { return Promise.resolve(this); } };
    `, context);
    return (script) => vm.runInContext(script, context);
}

test('the header toggle switches saved light and dark palettes with a circular reveal', async () => {
    const evaluate = surface('chatMedia', 'appearanceView');
    evaluate('let shell; const terminalPanel = { hidden: true }, ideExecutions = new Map(), ideRoot = { hidden: true }, ideActive = null;');
    evaluate(evaluate('chatMediaView()'));
    evaluate(evaluate('appearanceView()'));
    evaluate(`
        const root = document.documentElement;
        updateAppearanceTeam('/team', '/workspace');
        receiveAppearance({ value: requests.at(-1).value, ok: true, theme: 'default-light', custom: {},
            fonts: { header: 'Inter', body: 'fonts/readable.woff2', code: 'JetBrains Mono' } });
        assert.equal(root.dataset.theme, 'dark');
        assert.equal(document.getElementById('theme-moon-icon').style.display, 'none');
        const canvas = root.style['--chat-canvas'];
        const toggle = document.getElementById('btn-theme-toggle');
        toggle.onclick({ currentTarget: toggle });
        assert.equal(root.dataset.theme, 'light');
        assert.notEqual(root.style['--chat-canvas'], canvas);
        assert.deepEqual(activeAppearancePalette, appearanceCatalog['default-light']);
        assert.equal(appearanceTerminalTheme().background, appearanceCatalog['default-light'][0]);
        assert.equal(root.style['--brand-teal'], appearanceCatalog['default-light'][8]);
        assert.equal(appearanceOpen(), false);
        assert.equal(animations.at(-1), 'circle');
        assert.equal(document.getElementById('theme-sun-icon').style.display, 'none');
        assert.equal(document.head.children.some(link => link.href.startsWith('https://fonts.googleapis.com/') && link.href.includes('Inter')), true);
        const font = requests.find(request => request.operation === 'font');
        assert.equal(font.path, 'fonts/readable.woff2');
        assert.equal(font.workspace, '/workspace');
        receiveChatMedia({ value: font.value, ok: true, data: 'data:font/woff2;base64,d09GMg==' });

        openAppearance();
        const fonts = savedAppearanceFonts;
        scrollBody.scrollTop = 90;
        appearanceFilter.value = 'TOKYO  night-light';
        appearanceFilter.oninput();
        assert.equal(scrollBody.scrollTop, 0);
        assert.deepEqual(appearanceList.children.map(button => button.children[0]?.textContent), ['tokyo-night-light']);
        const savePalette = name => {
            const option = appearanceList.children.find(button => button.children[0]?.textContent === name);
            assert.ok(option);
            option.onclick();
            const circles = option.children[1].children;
            assert.equal(root.style['--brand-primary'], circles[3].style.backgroundColor);
            assert.equal(root.style['--theme-secondary'], circles[4].style.backgroundColor);
            appearanceApplyButton.onclick();
            const request = requests.at(-1);
            assert.equal(request.action, 'appearance_set_theme');
            assert.equal(request.name, name);
            receiveAppearance({ value: request.value, ok: true, theme: name, fonts });
        };
        assert.equal(document.getElementById('appearance-tone-light').attributes['aria-pressed'], 'true');
        assert.equal(appearanceList.children.some(button => button.children[0]?.textContent === 'tokyo-night'), false);
        savePalette('tokyo-night-light');
        document.getElementById('appearance-tone-dark').onclick();
        assert.deepEqual(activeAppearancePalette, appearanceCatalog['tokyo-night']);
        assert.equal(appearanceFilter.value, 'TOKYO  night-light');
        appearanceFilter.value = '';
        appearanceFilter.oninput();
        savePalette('catppuccin-mocha');
        toggle.onclick({ currentTarget: toggle });
        assert.deepEqual(activeAppearancePalette, appearanceCatalog['tokyo-night-light']);
        toggle.onclick({ currentTarget: toggle });
        assert.deepEqual(activeAppearancePalette, appearanceCatalog['catppuccin-mocha']);
        assert.equal(localStorage.getItem('federaide-palette-light:/team'), 'tokyo-night-light');
        assert.equal(localStorage.getItem('federaide-palette-dark:/team'), 'catppuccin-mocha');

        openAppearance('ui');
        assert.equal(appearanceTab, 'ui');
        assert.equal(document.getElementById('appearance-header').value, 'Inter');
        assert.equal(document.getElementById('appearance-body').value, 'fonts/readable.woff2');
        assert.equal(document.getElementById('appearance-code').value, 'JetBrains Mono');
    `);
    await tick();
    evaluate(`assert.equal(notifications.includes('FederaideFont1'), true)`);
    assert.match(read('appearanceView.js'), /grid-template-rows:\s*auto auto minmax\(0, 1fr\)/);
    assert.match(read('App.js'), /vt-circle-reveal 900ms cubic-bezier/);
});

test('the app background saves PNGs, restores their controls, and removes the image', async () => {
    const evaluate = surface('chatMedia', 'appearanceView');
    evaluate('let shell; const terminalPanel = { hidden: true }, ideExecutions = new Map(), ideRoot = { hidden: true }, ideActive = null;');
    evaluate(evaluate('chatMediaView()'));
    evaluate(`
        let storedBackground;
        const indexedDB = {
            open() {
                const request = { result: {
                    transaction() {
                        const transaction = { objectStore: () => ({
                            get: () => ({ result: storedBackground }),
                            put: value => { storedBackground = value; return {}; },
                            delete: () => { storedBackground = undefined; return {}; },
                        }) };
                        Promise.resolve().then(() => transaction.oncomplete());
                        return transaction;
                    },
                } };
                Promise.resolve().then(() => request.onsuccess());
                return request;
            },
        };
        const URL = { createObjectURL: () => 'blob:background', revokeObjectURL() {} };
        const Image = class { decode() { return Promise.resolve(); } };
        const appSurface = document.getElementById('app-main');
        appSurface.toggleAttribute = (name, value) => { appSurface.attributes[name] = value; };
    `);
    evaluate(evaluate('appearanceView()'));
    await tick();
    await evaluate(`(async () => {
        const picker = document.getElementById('cfg-background-file');
        assert.equal(picker.disabled, false);
        const png = new Uint8Array([137, 80, 78, 71, 13, 10, 26, 10]).buffer;
        picker.files = [{ name: 'background.png', size: 8, slice: () => ({ arrayBuffer: async () => png }) }];
        await picker.onchange();
        assert.equal(storedBackground.name, 'background.png');
        assert.equal(appSurface.attributes['data-background-image'], true);
        picker.files = [{ name: 'invalid.png', size: 8, slice: () => ({ arrayBuffer: async () => new ArrayBuffer(8) }) }];
        await picker.onchange();
        assert.equal(storedBackground.name, 'background.png');
        assert.equal(document.getElementById('cfg-background-status').textContent, 'Choose a valid PNG image.');

        const blur = document.getElementById('cfg-background-blur');
        const transparency = document.getElementById('cfg-background-transparency');
        const layout = document.getElementById('cfg-background-layout');
        const scale = document.getElementById('cfg-background-scale');
        layout.value = 'tile';
        layout.onchange();
        scale.value = '33';
        scale.oninput();
        const x = document.getElementById('cfg-background-x');
        x.value = '25';
        x.oninput();
        blur.value = '0';
        blur.oninput();
        transparency.value = '100';
        transparency.oninput();
        initializeAppBackground();
        assert.equal(appSurface.style['--bg-repeat'], 'repeat');
        assert.equal(appSurface.style['--bg-fit'], '33% auto');
        assert.equal(appSurface.style['--bg-x'], '25%');
        assert.equal(blur.value, '0');
        assert.equal(transparency.value, '100');
        assert.equal(appSurface.style['--app-background-blur'], '0px');
        assert.equal(appSurface.style['--app-background-opacity'], '0');
    })()`);
    await tick();
    await evaluate(`(async () => {
        assert.equal(document.getElementById('cfg-background-status').textContent, 'background.png');
        await document.getElementById('cfg-background-remove').onclick();
        assert.equal(storedBackground, undefined);
        assert.equal(appSurface.attributes['data-background-image'], false);
    })()`);
});

test('image and PDF previews replace their references without hiding other files', async () => {
    const evaluate = surface('chatMedia');
    evaluate(evaluate('chatMediaView()'));
    evaluate(String.raw`
        const prompt = 'Please compare &front.png &plans/First\\ Page.PDF, then read &notes.txt.\n&front.png';
        const display = extractChatAttachments(prompt);
        assert.equal(display.text, 'Please compare, then read &notes.txt.\n');
        assert.deepEqual([...display.paths], ['front.png', 'plans/First Page.PDF']);

        const imagesOnly = extractChatAttachments('&front.png &back.webp');
        assert.equal(imagesOnly.text, '');
        assert.deepEqual([...imagesOnly.paths], ['front.png', 'back.webp']);
        assert.equal(extractChatAttachments('Keep &notes.txt, &&check and A&B.').text, 'Keep &notes.txt, &&check and A&B.');
        assert.equal(extractChatAttachments('&file:///photo.png').text, '&file:///photo.png');

        const parent = new Element();
        appendChatImages(parent, ['missing.png'], true);
        const image = parent.children[0];
        image.hasAttribute = name => image[name] !== undefined;
        image.replaceWith = text => parent.replaceChildren(text);
        receiveChatMedia({ value: requests.at(-1).value, ok: false });
    `);
    await tick();
    evaluate("assert.deepEqual(parent.children, ['&missing.png']);");
});

test('an Android PDF renderer failure retries the same page through Fedlite', async () => {
    const evaluate = surface('chatMedia');
    evaluate(evaluate('chatMediaView()'));
    evaluate(`
        const parent = new Element();
        attachChatPDF(parent, 'Report #1.pdf', '/workspace');
        assert.equal(requests.at(-1).operation, 'pdf');
        receiveChatMedia({ value: requests.at(-1).value, ok: false, nativeFailed: true, detail: 'Native renderer unavailable' });
    `);
    await tick();
    evaluate(`
        assert.equal(requests.at(-1).operation, 'pdf_recovery');
        assert.equal(requests.at(-1).path, 'Report #1.pdf');
        assert.equal(requests.at(-1).page, 0);
        receiveChatMedia({ type: 'chat_media_chunk', value: requests.at(-1).value, data: 'data:image/png;base64,' });
        receiveChatMedia({ type: 'chat_media_chunk', value: requests.at(-1).value, data: 'YQ==' });
        receiveChatMedia({ value: requests.at(-1).value, ok: true, total: 1, width: 612, height: 792 });
    `);
    await tick();
    evaluate(`assert.equal(parent.children[0].children[0].children[0].children[0].src, 'data:image/png;base64,YQ==');`);
});

test('one inline PDF contains every page and its full-screen viewer handles swipe, pinch, and long press', async () => {
    const evaluate = surface('chatMedia');
    evaluate(evaluate('chatMediaView()'));
    evaluate(`
        const parent = new Element();
        const pageImage = 'data:image/png;base64,YQ==';
        attachChatPDF(parent, 'sample.pdf');
        const respond = (page, width = 100, height = 200) => {
            assert.equal(requests.at(-1).page, page);
            receiveChatMedia({ value: requests.at(-1).value, ok: true, total: 2, width, height, data: pageImage });
        };
        respond(0);
    `);
    await tick();
    evaluate('respond(1, 200, 100)');
    await tick();
    evaluate(`
        assert.equal(parent.children.length, 1);
        const pages = parent.children[0].children[0];
        assert.equal(pages.children.length, 2);
        assert.equal(pages.children[1].children[0].src, pageImage);
        for (const page of pages.children) {
            assert.equal(page.style.aspectRatio, '');
            assert.equal(page.children[0].className, 'chat-media-image chat-pdf-image');
        }
        assert.equal(pages.children[1].children[0].width, 200);
        const pointer = (id, x, y) => ({ pointerId: id, button: 0, clientX: x, clientY: y });
        const hold = () => {
            const [id, callback] = [...timers].at(-1);
            timers.delete(id);
            callback();
        };
        pages.children[1].children[0].dispatch('pointerdown', pointer(1, 200, 90));
        hold();
        assert.equal(chatViewer.index, 1);
        assert.equal(chatViewer.root.children.length, 1);
        const viewport = chatViewer.root.children[0];
        const picture = viewport.children[0];
        assert.equal(picture.className, 'chat-pdf-image');
        picture.offsetWidth = picture.offsetHeight = 100;
        viewport.clientWidth = viewport.clientHeight = 100;
        viewport.dispatch('pointerdown', pointer(1, 100, 90));
        viewport.dispatch('pointerup', pointer(1, 220, 90));
        assert.equal(chatViewer.index, 0);
        viewport.dispatch('pointerdown', pointer(1, 100, 230));
        viewport.dispatch('pointerup', pointer(1, 100, 100));
        assert.equal(chatViewer.index, 1);
        viewport.dispatch('pointerdown', pointer(1, 100, 100));
        viewport.dispatch('pointerup', pointer(1, 100, 230));
        assert.equal(chatViewer.index, 0);
        viewport.dispatch('pointerdown', pointer(1, 80, 100));
        viewport.dispatch('pointerdown', pointer(2, 120, 100));
        viewport.dispatch('pointermove', pointer(2, 160, 100));
        assert.match(picture.style.transform, /scale\\(2\\)/);
        viewport.dispatch('pointerup', pointer(2, 160, 100));
        const beforePan = picture.style.transform;
        viewport.dispatch('pointermove', pointer(1, 60, 100));
        assert.notEqual(picture.style.transform, beforePan);
        assert.equal(chatViewer.index, 0);
        viewport.dispatch('pointerdown', pointer(2, 140, 100));
        viewport.dispatch('pointermove', pointer(2, 100, 100));
        assert.equal(picture.style.transform, 'translate(0px,0px) scale(1)');
        viewport.dispatch('pointerup', pointer(2, 100, 100));
        viewport.dispatch('pointerup', pointer(1, 60, 100));
        viewport.dispatch('pointerdown', pointer(3, 130, 130));
        hold();
        assert.equal(chatViewer, null);
        assert.deepEqual(notifications.slice(-2).map(message => message.open), [true, false]);
    `);
});

test('terminal mode switches animate and closing waits for the transition', async () => {
    const evaluate = surface('terminalView');
    evaluate(evaluate('terminalView()'));
    evaluate(`
        terminalPanel.animate = (frames, options) => {
            animations.push({ frames, options });
            return { finished: Promise.resolve(), cancel() {} };
        };
        terminalPanel.hidden = false;
        setTerminalFullscreen(true, true);
        assert.equal(animations.at(-1).frames[0].opacity, 0);
        setTerminalFullscreen(false);
        assert.equal(animations.at(-1).frames[0].transformOrigin, 'top left');
        hideTerminal();
        assert.equal(terminalPanel.hidden, false);
    `);
    await tick();
    evaluate('assert.equal(terminalPanel.hidden, true)');
    assert.match(read('App.js'), /display 240ms allow-discrete/);
});


test('terminal modifiers combine, unlatch after input, and encode modified arrow keys', () => {
    const evaluate = surface('terminalView');
    evaluate(`
        const buttons = ['ctrl', 'alt', 'up'].map(key => {
            const button = new Element();
            button.dataset.terminalKey = key;
            return button;
        });
        document.getElementById('terminal-panel').querySelectorAll = () => buttons;
    `);
    evaluate(evaluate('terminalView()'));
    evaluate(`
        shellID = 'term_1';
        const [ctrl, alt, up] = buttons;
        ctrl.onclick(); sendTerminalKey('c'); sendTerminalKey('d');
        alt.onclick(); sendTerminalKey('b');
        ctrl.onclick(); alt.onclick(); up.onclick();
        ctrl.onclick(); ctrl.onclick(); sendTerminalKey('x');
        assert.deepEqual(requests.map(request => request.text), [String.fromCharCode(3), 'd', '\\x1bb', '\\x1b[1;7A', 'x']);
        assert.equal(ctrl.attributes['aria-pressed'], 'false');
        assert.equal(alt.attributes['aria-pressed'], 'false');
    `);
});

test('appearance loads workspace and Google search results and saves a square radius', async () => {
    const evaluate = surface('chatMedia', 'appearanceView');
    evaluate('let shell; const terminalPanel = { hidden: true }, ideExecutions = new Map(), ideRoot = { hidden: true }, ideActive = null;');
    evaluate(evaluate('chatMediaView()'));
    evaluate(evaluate('appearanceView()'));
    evaluate(`
        const tone = document.getElementById('btn-theme-toggle');
        tone.onpointerdown({ isPrimary: true, button: 0, clientX: 50, clientY: 60 });
        timers.get(toneHold)();
        assert.equal(appearanceOpen(), true);
        assert.equal(notifications.some(value => value.hold === true), true);
        tone.onclick({ currentTarget: tone, detail: 1 });
        assert.equal(document.documentElement.dataset.theme, 'dark');
        selectAppearanceTab('ui');

        const chatMarginSlider = document.getElementById('appearance-chat-margin');
        const composerMarginSlider = document.getElementById('appearance-composer-margin');
        const marginChatPanel = document.getElementById('chat-container');
        assert.equal(marginChatPanel.style.paddingInline, '6%');
        assert.equal(chatDock.style.paddingInline, '6%');
        chatMarginSlider.value = '12';
        chatMarginSlider.oninput();
        assert.equal(chatDock.style.paddingInline, '12%');
        composerMarginSlider.value = '14';
        composerMarginSlider.oninput();
        assert.equal(chatDock.style.paddingInline, '12%');
        assert.equal(localStorage.getItem('federaide-side-margin-composer'), 'linked');
        composerMarginSlider.onblur();
        assert.equal(composerMarginSlider.value, '12');
        composerMarginSlider.value = '0';
        composerMarginSlider.oninput();
        assert.equal(marginChatPanel.style.paddingInline, '12%');
        assert.equal(chatDock.style.paddingInline, '0%');
        assert.equal(localStorage.getItem('federaide-side-margin-chat'), '12');
        assert.equal(localStorage.getItem('federaide-side-margin-composer'), '0');

        const workspaceReply = requests.find(request => request.action === 'appearance_list_fonts');
        receiveAppearance({ value: workspaceReply.value, ok: true, workspace_fonts: ['assets/NovaNerdFont.ttf'] });
        receiveGoogleAppearanceFonts([['Nova Mono', true], ['Roboto', false]]);
        const code = document.getElementById('appearance-code');
        const choices = document.getElementById('appearance-code-results');
        code.value = 'nova';
        code.oninput();
        assert.equal(code.attributes['aria-expanded'], 'true');
        assert.equal(choices.children.map(option => option.textContent).join(', '), 'Default, assets/NovaNerdFont.ttf');
        onlineFontInput.value = 'Nova';
        onlineFontInput.oninput();
        assert.match(document.getElementById('appearance-downloads').children[0].textContent, /Nova Mono/);
        choices.children[1].onclick();
        assert.equal(choices.hidden, true);
        const request = requests.find(request => request.operation === 'font');
        assert.equal(request.path, 'assets/NovaNerdFont.ttf');
        assert.equal(appearanceHasFileGlyph(''), false);
        receiveChatMedia({ value: request.value, ok: true, data: 'data:font/ttf;base64,AAEAAA==' });

        const radius = document.getElementById('appearance-radius');
        assert.equal(document.documentElement.style['--ui-radius'], '6px');
        assert.equal(document.documentElement.style['--panel-feather'], '28px');
        const defaultMask = chatContainer.style['--chat-mask'];
        assert.match(defaultMask, /0\.2788/);
        const base = document.getElementById('appearance-feather_base');
        const top = document.getElementById('appearance-feather_top');
        const bottom = document.getElementById('appearance-feather_bottom');
        base.value = '30.5';
        base.oninput();
        assert.notEqual(chatContainer.style['--chat-mask'], defaultMask);
        const shiftedCurve = chatContainer.style['--chat-mask'];
        top.value = '-11';
        top.oninput();
        bottom.value = '4';
        bottom.oninput();
        assert.equal(document.documentElement.style['--panel-feather-top'], '-11px');
        assert.equal(document.documentElement.style['--panel-feather-bottom'], '4px');
        assert.equal(document.documentElement.dataset.chatTopOverlap, 'true');
        assert.equal(document.documentElement.dataset.chatBottomOverlap, 'false');
        assert.equal(chatContainer.style['--chat-mask'], shiftedCurve);
        const feather = document.getElementById('appearance-feather');
        feather.value = '18';
        feather.oninput();
        assert.equal(document.documentElement.style['--panel-feather'], '18px');
        feather.value = '0';
        document.getElementById('input-dock').offsetHeight = 160;
        bottom.value = '-512';
        bottom.oninput();
        feather.oninput();
        assert.equal(document.documentElement.style['--panel-feather'], '0px');
        assert.equal(document.documentElement.style['--panel-feather-top'], '-11px');
        assert.equal(document.documentElement.style['--panel-feather-bottom'], '-512px');
        assert.equal(document.documentElement.style['--chat-dock-height'], '160px');
        assert.equal(document.documentElement.dataset.chatBottomOverlap, 'true');
        assert.equal(chatContainer.style['--chat-mask'], 'none');
        radius.value = '0';
        radius.oninput();
        assert.equal(document.documentElement.style['--ui-radius'], '0px');
        const scale = document.getElementById('appearance-font_scale');
        assert.equal(scale.value, 100);
        assert.equal(document.documentElement.style['--ui-font-scale'], '100%');
        scale.value = '125';
        scale.oninput();
        assert.equal(document.documentElement.style['--ui-font-scale'], '125%');
        document.getElementById('appearance-apply').onclick();
        const save = requests.at(-1);
        assert.equal(save.action, 'appearance_set_fonts');
        assert.equal(save.settings.radius, 0);
        assert.equal(save.settings.feather, 0);
        assert.equal(save.settings.feather_base, 30.5);
        assert.equal(save.settings.feather_top, -11);
        assert.equal(save.settings.feather_bottom, -512);
        assert.equal(save.settings.code, 'assets/NovaNerdFont.ttf');
        assert.equal(save.settings.font_scale, 125);
        receiveAppearance({ value: save.value, ok: true, fonts: save.settings });
        closeAppearance();
        assert.equal(document.documentElement.style['--ui-font-scale'], '125%');
        assert.equal(localStorage.getItem('federaide-appearance-font_scale'), '125');
    `);
    await tick();
    evaluate(`
        const glyphContext = {
            font: '', glyph: '', clearRect() {},
            fillText(glyph) { this.glyph = glyph; },
            getImageData() { return { data: [Number(this.font.includes('FederaideFont') && this.glyph === '')] }; },
        };
        appearanceGlyphCanvas = { getContext: () => glyphContext };
        assert.equal(appearanceHasFileGlyph(''), true);
        assert.equal(appearanceHasFileGlyph(''), false);
    `);
    assert.match(read('App.js'), /margin-block: min\(var\(--top-offset\), 20%\) min\(var\(--bottom-offset\), 20%\)/);
    assert.match(read('App.js'), /--top-offset: max\(-1 \* var\(--chat-header-height\), var\(--panel-feather-top, 0px\)\)/);
    assert.match(read('App.js'), /--bottom-offset: max\(-1 \* var\(--chat-dock-height, 0px\), var\(--panel-feather-bottom, 0px\)\)/);
    const markup = evaluate('appearanceMarkup()');
    assert.match(markup, /<label for="appearance-filter">Search themes<\/label>[\s\S]*?<div class="modal-body">\s*<div id="appearance-list"/);
    assert.doesNotMatch(markup, /<datalist/);
    assert.match(markup, /id="appearance-feather_top" type="number" inputmode="text"\s+min="-512"/);
    assert.match(markup, /data-appearance-tab="ui" aria-pressed="false">UI<\/button>/);
    for (const locale of ['en', 'bn', 'hi']) {
        for (const key of ['mobile_appearance_feather', 'mobile_appearance_feather_base', 'mobile_appearance_feather_top', 'mobile_appearance_feather_bottom', 'mobile_appearance_radius', 'mobile_appearance_tone_hint', 'mobile_startup_loading']) {
            assert.ok(catalog[locale][key]);
        }
    }
});

test('the masthead only shows the active agent mood while idle', () => {
    const evaluate = surface('innerLifeView');
    evaluate(`let activeAgentName = 'Rita', isNoMemorySession = false;
        const workingAgentsMap = new Map(), cachedAgents = [{ name: 'Rita' }, { name: 'Ben' }];`);
    evaluate(evaluate('innerLifeView()'));
    evaluate(`
        const mood = document.getElementById('header-mood');
        const badge = document.getElementById('header-affect-badge');
        refreshHeaderMood();
        timers.get(headerMoodRequest)();
        assert.equal(requests.at(-1).name, 'Rita');
        renderInnerLife({ agent_name: 'Rita', enabled: true, mood_label: 'curious', yearning: false });
        assert.equal(mood.hidden, false);
        assert.equal(badge.hidden, true);
        renderInnerLife({ agent_name: 'Rita', enabled: true, mood_label: 'curious', yearning: true });
        assert.equal(badge.hidden, false);
        assert.equal(badge.textContent, catalog.en.release_ready);
        const recent = { agent_name: 'Rita', enabled: true, mood_label: 'curious', afterglow: true };
        renderInnerLife(recent);
        assert.equal(badge.textContent, catalog.en.release_afterglow);
        const expirationCheck = headerAfterglowRefresh;
        timers.get(expirationCheck)();
        timers.get(headerMoodRequest)();
        assert.equal(requests.at(-1).name, 'Rita');
        renderInnerLife({ ...recent, afterglow: false });
        assert.equal(badge.hidden, true);
        assert.equal(timers.has(expirationCheck), false);
        renderInnerLife(recent);
        workingAgentsMap.set('Ben', '#112233');
        updateHeaderMood();
        assert.equal(mood.hidden, true);
        assert.equal(badge.hidden, true);
        workingAgentsMap.clear();
        updateHeaderMood();
        assert.equal(mood.hidden, false);
        assert.equal(badge.hidden, false);
        activeAgentName = 'Ben';
        updateHeaderMood();
        assert.equal(mood.hidden, true);
        assert.equal(badge.hidden, true);
        renderInnerLife({ agent_name: 'Ben', enabled: true, mood_label: 'calm' });
        assert.equal(mood.hidden, false);
        assert.equal(badge.hidden, true);
        activeAgentName = 'Rita';
        isNoMemorySession = true;
        updateHeaderMood();
        assert.equal(mood.hidden, true);
        assert.equal(badge.hidden, true);

        isNoMemorySession = false;
        innerLife.style.display = 'flex';
        innerLifeAgent.value = 'Rita';
        innerLifeRefresh.onclick();
        assert.equal(requests.at(-1).value, 'inspector_refresh');
        const profile = { agent_name: 'Rita', enabled: true, mood_label: 'curious', salience: 0.5,
            sensitivity: 1, resilience: 1, expressiveness: 'balanced' };
        renderInnerLife(profile);
        const overview = innerLifeBody.children[0];
        assert.equal(overview.children[0].textContent, 'curious');
        assert.equal(overview.children.length, 2);
    `);
});

test('Fedlite v5 affect labels and caution anchors render in each supported language', () => {
    for (const locale of ['en', 'bn', 'hi']) {
        const evaluate = surface('innerLifeView');
        evaluate(`setUILanguage('${locale}');`);
        evaluate(evaluate('innerLifeView()'));
        evaluate(`
            const lang = catalog['${locale}'];
            const parent = new Element();
            renderAffectAxes(parent, [
                { id: 'caution', label: 'Caution', value: 0.6, anchor: 'double-checking assumptions and tool calls' },
                { id: 'guardedness', label: 'Guardedness', value: 0.3, anchor: 'careful and treading lightly' },
            ]);
            assert.equal(parent.children[0].children[0].children[0].textContent, lang.mobile_lite_affect_axis_caution);
            assert.equal(parent.children[0].children[1].textContent, lang.mobile_lite_affect_anchor_double_checking_assumptions_and_tool_calls);
            assert.equal(parent.children[1].children[0].children[0].textContent, lang.mobile_lite_affect_axis_guardedness);
            assert.equal(localMoodLabel({ mood_label: 'cautious' }), lang.mood_cautious);
        `);
    }
});

test('VoxFederaide drafts play once ready and a closed modal discards late previews', async () => {
    const sent = [], played = [], removed = [];
    let stateCount = 0;
    const form = {
        agent: 'Rita', team: '/team', key: 'fixture-token', profile: { provider: 'voxfederaide', endpoint: 'http://voxfederaide:8080' },
        design: { name: 'rita-private', sample: 'Test sample', instructions: 'Calm and clear' },
    };
    const runtime = vm.createContext({
        assert, sent, played, removed,
        uiText: key => key,
        useCallback: fn => fn,
        useEffect: fn => fn(),
        useState: value => [stateCount++ === 0 ? form : value, () => {}],
        useRef: current => ({ current }),
        AppState: { currentState: 'active', addEventListener: () => ({ remove() {} }) },
        native: {
            playVoiceAudio: async path => { played.push(path); },
            deleteVoiceAudio: async path => { removed.push(path); },
            stopVoiceAudio: async () => {},
        },
    });
    const controller = read('voice.js').split('export function VoicePanel')[0]
        .replace(/^import .*;\n/gm, '').replace(/^export /gm, '');
    vm.runInContext(controller, runtime);
    await vm.runInContext(`(async () => {
        const voice = useVoice(native, async (data, _, id) => sent.push({ ...data, id }), () => {});
        voice.receive({ status: { team: '/team', session_id: 'chat' } });
        voice.runPreview('voice_draft', 'design');
        const draft = sent.at(-1);
        assert.equal(draft.settings.endpoint, 'http://voxfederaide:8080');
        assert.equal(draft.config, 'Calm and clear');
        assert.equal(draft.name, 'Rita');
        assert.equal(draft.filename, undefined);
        assert.equal(draft.source_path, undefined);
        assert.equal(voice.chooseWav, undefined);
        voice.receive({ type: 'response', action: draft.action, id: draft.id, pending: true, draft_id: 'draft-a' });
        voice.receive({ type: 'response', action: draft.action, id: draft.id, ok: true, draft_id: 'draft-a', audio_path: '/cache/preview.wav' });
        assert.equal(played[0], '/cache/preview.wav');
        voice.runPreview('voice_draft_accept');
        assert.equal(sent.at(-1).call_id, 'draft-a');
        voice.close();
        voice.runPreview('voice_draft', 'design');
        const late = sent.at(-1);
        voice.close();
        voice.receive({ type: 'response', action: late.action, id: late.id, ok: true, draft_id: 'draft-b', audio_path: '/cache/late.wav' });
        assert.equal(removed[0], '/cache/late.wav');
        assert.equal(sent.at(-1).action, 'voice_draft_discard');
        assert.equal(sent.at(-1).call_id, 'draft-b');
    })()`, runtime);
});

test('Voice settings keep typed fields through backgrounding and changes within the same team', async () => {
    const states = [], sent = [];
    const appState = { currentState: 'active', addEventListener: (_, listener) => {
        appState.change = listener;
        return { remove() {} };
    } };
    const runtime = vm.createContext({
        assert, states, sent, AppState: appState,
        uiText: key => key,
        useCallback: fn => fn,
        useEffect: fn => fn(),
        useState: initial => {
            const index = states.push(initial) - 1;
            return [initial, update => { states[index] = typeof update === 'function' ? update(states[index]) : update; }];
        },
        useRef: current => ({ current }),
        native: { stopVoiceAudio: async () => {} },
    });
    const controller = read('voice.js').split('export function VoicePanel')[0]
        .replace(/^import .*;\n/gm, '').replace(/^export /gm, '');
    vm.runInContext(controller, runtime);
    await vm.runInContext(`(async () => {
        const voice = useVoice(native, async (data, _, id) => sent.push({ ...data, id }), () => {});
        voice.receive({ status: { team: '/team', session_id: 'one' } });
        voice.open();
        voice.receive({ type: 'response', action: 'voice_get', id: sent.at(-1).id, ok: true, team: '/team',
            active_agent: 'Rita', agents: ['Rita', 'Danny'], voxfederaide_default: 'http://voxfederaide:8080' });
        voice.setForm(previous => ({ ...previous, key: 'typed-fixture',
            profile: { ...previous.profile, account: 'Bob' },
            design: { ...previous.design, instructions: 'Quiet delivery' } }));
        AppState.currentState = 'background';
        AppState.change('background');
        AppState.currentState = 'active';
        AppState.change('active');
        voice.receive({ status: { team: '/team', session_id: 'two' } });
        assert.equal(states[0].key, 'typed-fixture');
        assert.equal(states[0].profile.account, 'Bob');
        assert.equal(states[0].design.instructions, 'Quiet delivery');
        voice.receive({ status: { team: '/another-team', session_id: 'three' } });
        assert.equal(states[0], null);
    })()`, runtime);
});

test('Relationships default to the user’s display name and retain a manual selection on refresh', () => {
    const evaluate = surface('innerLifeView');
    const generated = evaluate('innerLifeView()');
    const start = generated.indexOf('            if (data.relationships?.some');
    const end = generated.indexOf('            for (const [title, items', start);
    evaluate(`
        Object.defineProperty(Element.prototype, 'options', { get() { return this.children; } });
        Element.prototype.append = function (...children) { children.forEach(child => this.appendChild(child)); };
        const innerLifeBody = new Element();
        let innerLifeTarget = '';
        const displayUserName = () => 'Alex Carter';
        const makeInnerLifeSection = (_, parent) => parent.appendChild(new Element());
        const renderAffectAxes = (panel, axes) => { panel.axes = axes; };
        const data = { relationships: [
            { name: 'Gary', is_user: false, axes: ['other'] },
            { name: 'User', is_user: true, axes: ['user'] },
        ] };
        function renderRelationships() { ${generated.slice(start, end)} }
        renderRelationships();
        const [select, panel] = innerLifeBody.children.at(-1).children;
        assert.equal(select.value, 'User');
        assert.equal(select.options[1].textContent, 'Alex Carter');
        assert.equal(panel.axes[0], 'user');
        select.value = 'Gary';
        select.onchange();
        renderRelationships();
        assert.equal(innerLifeBody.children.at(-1).children[0].value, 'Gary');
    `);
});

test('the composer shows contractors and chats while leaving terminals to the terminal controls', () => {
    const evaluate = surface('backgroundActivity');
    evaluate(`
        const navigated = [];
        function openBackgroundSessions(id) { navigated.push(id); }
        document.addEventListener = () => {};
    `);
    evaluate(evaluate('backgroundActivity()'));
    evaluate(`
        updateBackgroundActivityTeam('/team');
        const request = requests.at(-1);
        assert.equal(request.action, 'background_activity');
        const items = [
            { id: 'one', kind: 'contractor', name: 'Example', state: 'waiting' },
            { id: 'two', kind: 'terminal', state: 'running' },
            { id: 'three', kind: 'chat', name: 'Notes', state: 'queued' },
            { id: 'four', kind: 'shell', state: 'quiet' },
            { id: 'five', kind: 'execution', state: 'running' },
        ];
        receiveBackgroundActivity({ ok: true, team: '/other', value: request.value, items });
        assert.equal(activityStrip.childElementCount, 0);
        receiveBackgroundActivity({ ok: true, team: '/team', value: request.value, items });
        assert.deepEqual(activityStrip.children.map(chip => chip.dataset.kind), ['contractor', 'chat']);
        assert.deepEqual(activityStrip.children.map(chip => chip.dataset.state), ['waiting', 'queued']);
        activityStrip.children[1].onclick();
        assert.deepEqual(navigated, ['three']);
        receiveBackgroundActivity({ ok: true, team: '/team', value: request.value,
            items: items.filter(item => item.kind !== 'contractor' && item.kind !== 'chat') });
        assert.equal(activityStrip.hidden, true);
        updateBackgroundActivityTeam('/next');
        receiveBackgroundActivity({ ok: true, team: '/team', value: request.value, items });
        assert.equal(activityStrip.hidden, true);
    `);
});

test('terminal pipelines preview streamed media markers without printing them as output', () => {
    const evaluate = surface('chatActivity');
    const activity = evaluate('chatActivity()');
    const start = activity.indexOf('function renderToolResult(');
    const end = activity.indexOf('function searchOutcome(', start);
    evaluate(`
        const previews = [], terminalOutput = [];
        const chatWorkspace = '/workspace';
        function contractorOutput(_, output) { return output; }
        function toolPDFPath() {}
        function isMobileDisplayTool() { return false; }
        function isTerminalTool(name) { return name === 'run_terminal_command'; }
        function isYouTubeTool() { return false; }
        function extractChatImages(text) { return { text, images: [] }; }
        function appendChatImages() {}
        function appendMobileDisplay(_, id, workspace) { previews.push([id, workspace]); }
        function terminalResultText(text) { return text; }
        function showTerminalOutput(_, text) { terminalOutput.push(text.trim()); }
    `);
    evaluate(activity.slice(start, end));
    evaluate(`
        const id = 'a'.repeat(32) + '.png';
        const marker = '[Mobile Display: ' + id + ']';
        const entry = {
            args: {}, result: { name: 'run_terminal_command', truncated: true },
            media: new Element(), output: new Element(), streamText: 'Generator finished\\n' + marker,
        };
        renderToolResult(entry, 'Truncated console text');
        assert.deepEqual(previews, [[id, '/workspace']]);
        assert.deepEqual(terminalOutput, ['Generator finished']);
        previews.length = 0;
        renderToolResult(entry, marker);
        assert.equal(previews.length, 1);
        previews.length = 0;
        entry.result.failed = true;
        renderToolResult(entry, marker);
        assert.equal(previews.length, 0);
    `);
});

test('the composer waterfall scrolls horizontally, saves its direction, and clears between captures', () => {
    const evaluate = surface('voiceWaterfall');
    evaluate(`
        const waterfallCalls = [], motion = { matches: false };
        window.matchMedia = () => motion;
        const meter = document.getElementById('voice-waterfall');
        meter.hidden = true;
        meter.width = 288;
        meter.height = 96;
        meter.parentElement = new Element();
        meter.parentElement.toggleAttribute = function (name, active) { this.attributes[name] = active; };
        meter.getContext = () => ({
            drawImage: (...args) => waterfallCalls.push(['scroll', ...args.slice(1)]),
            fillRect: (...args) => waterfallCalls.push(['band', ...args]),
            clearRect: (...args) => waterfallCalls.push(['clear', ...args]),
        });
    `);
    evaluate(evaluate('voiceWaterfall()'));
    evaluate(`
        const bands = Array(24).fill(0);
        bands[5] = 220;
        receiveVoiceSpectrum({ id: 'mic-a', bands });
        assert.equal(waterfallCalls.length, 0);
        setVoiceWaterfallCapture('mic-a');
        assert.equal(meter.hidden, false);
        assert.equal(meter.dataset.direction, 'right-to-left');
        receiveVoiceSpectrum({ id: 'mic-a', bands });
        assert.deepEqual(waterfallCalls.at(-3), ['scroll', 3, 0, 285, 96, 0, 0, 285, 96]);
        assert.deepEqual(waterfallCalls.at(-1), ['band', 285, 72, 2, 3]);
        setVoiceWaterfallDirection('left-to-right');
        assert.equal(localStorage.getItem('federaide-voice-waterfall-direction'), 'left-to-right');
        assert.equal(meter.dataset.direction, 'left-to-right');
        assert.deepEqual(waterfallCalls.at(-1), ['clear', 0, 0, 288, 96]);
        receiveVoiceSpectrum({ id: 'mic-a', bands });
        assert.deepEqual(waterfallCalls.at(-3), ['scroll', 0, 0, 285, 96, 3, 0, 285, 96]);
        assert.deepEqual(waterfallCalls.at(-1), ['band', 0, 72, 2, 3]);
        setVoiceWaterfallCapture('mic-b');
        assert.deepEqual(waterfallCalls.at(-1), ['clear', 0, 0, 288, 96]);
        const callCount = waterfallCalls.length;
        receiveVoiceSpectrum({ id: 'mic-a', bands });
        motion.matches = true;
        receiveVoiceSpectrum({ id: 'mic-b', bands });
        assert.equal(waterfallCalls.length, callCount);
        setVoiceWaterfallCapture('');
        assert.equal(meter.hidden, true);
        assert.equal(meter.parentElement.attributes['data-recording'], false);
    `);
});

test('the composer restores its saved waterfall direction', () => {
    const evaluate = surface('voiceWaterfall');
    evaluate(`
        localStorage.setItem('federaide-voice-waterfall-direction', 'left-to-right');
        window.matchMedia = () => ({ matches: false });
        const meter = document.getElementById('voice-waterfall');
        meter.parentElement = new Element();
        meter.getContext = () => null;
    `);
    evaluate(evaluate('voiceWaterfall()'));
    evaluate(`assert.equal(meter.dataset.direction, 'left-to-right');`);
});

test('Voice keeps dictation in the composer and ignores audio from a departed chat', async () => {
    const published = [], sent = [], played = [], removed = [], vibrations = [];
    const jobs = new Set();
    const runtime = vm.createContext({
        assert,
        uiText: key => key,
        setTimeout: fn => { jobs.add(fn); return fn; },
        clearTimeout: fn => jobs.delete(fn),
        useCallback: fn => fn,
        useEffect: fn => fn(),
        useState: value => [value, () => {}],
        useRef: current => ({ current }),
        AppState: { currentState: 'active', addEventListener: () => ({ remove() {} }) },
        PermissionsAndroid: { request: async () => 'granted', PERMISSIONS: { RECORD_AUDIO: 'mic' }, RESULTS: { GRANTED: 'granted' } },
        native: {
            startVoiceRecording: async () => {},
            voiceRecordingSpectrum: async () => Array(24).fill(128),
            stopVoiceRecording: async () => {
                assert.equal(vibrations.at(-1), true);
                return '/cache/fedlite-voice-record-test.wav';
            },
            discardVoiceRecording: async () => {},
            playVoiceAudio: async path => { played.push(path); },
            deleteVoiceAudio: async path => { removed.push(path); },
            stopVoiceAudio: async () => {},
        },
        published, sent, played, removed, vibrations, jobs,
    });
    const controller = read('voice.js').split('export function VoicePanel')[0]
        .replace(/^import .*;\n/gm, '').replace(/^export /gm, '');
    vm.runInContext(controller, runtime);
    await vm.runInContext(`(async () => {
        const voice = useVoice(native, async (request, _, id) => sent.push({ ...request, id }), event => {
            if (event.type === 'voice_haptic') vibrations.push(event.hold);
            else published.push(event);
        });
        voice.setEnabled(true);
        voice.receive({ status: { team: '/team', session_id: 'one', active_agent: 'Rita' } });
        voice.receive({ type: 'response', action: 'voice_get', team: '/team', ok: true, active_agent: 'Rita',
            speech: { Rita: { provider: 'elevenlabs', auto: true }, Mira: { provider: 'voxfederaide' } },
            dictation: { Rita: { provider: 'voxfederaide', model: 'small', has_key: true },
                Mira: { provider: 'elevenlabs', has_key: true }, Danny: {} } });
        voice.speak('Mira', 'Automatic playback is off.', true);
        assert.equal(sent.at(-1).action, 'voice_get');
        voice.speak('Rita', 'A reply', true);
        const first = sent.at(-1);
        assert.equal(first.action, 'voice_speak');
        assert.equal(published.at(-1).pending, true);
        voice.speak('Rita', 'A reply');
        assert.equal(sent.at(-1).id, first.id);
        voice.receive({ status: { team: '/team', session_id: 'two' } });
        assert.ok(published.some(message => message.type === 'voice_playback' && message.pending === false));
        voice.receive({ type: 'response', action: 'voice_speak', id: first.id, ok: true,
            team: '/team', session_id: 'one', audio_paths: ['/cache/old.wav'] });
        assert.equal(removed.join(','), '/cache/old.wav');
        assert.equal(played.length, 0);
        await voice.dictate('start');
        assert.equal(published.at(-1).recording, true);
        const capture = published.at(-1).capture_id;
        const poll = [...jobs][0];
        jobs.delete(poll);
        await poll();
        assert.equal(published.at(-1).type, 'voice_spectrum');
        assert.equal(published.at(-1).id, capture);
        assert.equal(published.at(-1).bands.length, 24);
        assert.equal(vibrations.join(','), 'true');
        await voice.dictate('release');
        assert.equal(vibrations.join(','), 'true,false');
        const transcription = sent.at(-1);
        assert.equal(transcription.action, 'voice_transcribe');
        assert.equal(transcription.name, 'Rita');
        assert.equal(transcription.session_id, 'two');
        assert.equal(published.at(-1).text, 'mobile_voice_transcribing');
        await voice.dictate('start');
        assert.equal(published.at(-1).recording, true);
        await voice.dictate('release');
        const replacement = sent.at(-1);
        assert.equal(sent.at(-2).action, 'voice_transcribe_cancel');
        assert.equal(sent.at(-2).call_id, transcription.id);
        voice.receive({ type: 'response', action: 'voice_transcribe', id: transcription.id, ok: true,
            team: '/team', session_id: 'two', transcript: 'Discarded draft' });
        assert.equal(published.at(-1).text, 'mobile_voice_transcribing');
        voice.receive({ type: 'response', action: 'voice_transcribe', id: replacement.id, ok: false,
            team: '/team', session_id: 'two', code: 'voice_provider_error' });
        assert.equal(published.at(-1).error, true);
        assert.equal(published.at(-1).text, 'mobile_voice_provider_error');
        await voice.dictate('start');
        await voice.dictate('release');
        const stalled = sent.at(-1);
        assert.equal(jobs.size, 1);
        [...jobs][0]();
        assert.equal(published.at(-1).text, 'mobile_voice_dictation_timeout');
        assert.equal(sent.at(-1).call_id, stalled.id);
        await voice.dictate('start');
        await voice.dictate('release');
        voice.receive({ type: 'response', action: 'voice_transcribe', id: sent.at(-1).id, ok: true,
            team: '/team', session_id: 'two', transcript: 'A draft' });
        assert.equal(published.at(-1).type, 'voice_transcript');
        assert.equal(published.at(-1).text, 'A draft');
        voice.speak('Rita', 'A new reply', true);
        const speech = sent.at(-1);
        await voice.dictate('start');
        voice.setEnabled(false);
        assert.equal(published.at(-1).recording, false);
        assert.equal(published.at(-1).speech.length, 0);
        const requestsBefore = sent.length;
        await voice.dictate('start');
        voice.speak('Rita', 'Muted reply', true);
        assert.equal(sent.length, requestsBefore);
        voice.receive({ type: 'response', action: 'voice_speak', id: speech.id, ok: true,
            team: '/team', session_id: 'two', audio_paths: ['/cache/muted.wav'] });
        assert.equal(played.length, 0);
        voice.setEnabled(true);
        assert.equal(published.at(-1).speech.join(','), 'Rita,Mira');
        await voice.dictate('start');
        assert.equal(published.at(-1).recording, true);
        await voice.dictate('cancel');
        voice.receive({ status: { team: '/team', session_id: 'two', active_agent: 'Danny' } });
        assert.equal(published.at(-1).dictation, false);
        await voice.dictate('start');
        assert.equal(published.at(-1).recording, false);
        voice.receive({ status: { team: '/team', session_id: 'two', active_agent: 'Mira' } });
        assert.equal(published.at(-1).dictation, true);
        await voice.dictate('start');
        await voice.dictate('release');
        assert.equal(sent.at(-1).name, 'Mira');
        const priorAgent = sent.at(-1);
        voice.receive({ status: { team: '/team', session_id: 'two', active_agent: 'Rita' } });
        assert.equal(sent.at(-1).call_id, priorAgent.id);
        voice.receive({ type: 'response', action: 'voice_transcribe', id: priorAgent.id, ok: true,
            team: '/team', session_id: 'two', transcript: 'Stale' });
        assert.notEqual(published.at(-1).type, 'voice_transcript');
        assert.equal(sent.filter(request => request.action === 'input').length, 0);
    })()`, runtime);
});


test('Send taps submit while a completed or cancelled hold controls dictation only', () => {
    const handlers = {};
    const phases = [];
    let timeout;
    let submits = 0;
    const button = {
        addEventListener: (type, fn) => { handlers[type] = fn; },
        setPointerCapture() {},
        contains: node => node === button,
    };
    const script = read('App.js').split("        const sendButton = document.getElementById('btn-send');")[1]
        .split('        let modeLongPressTimer')[0];
    vm.runInNewContext('const sendButton = button;' + script, {
        button,
        document: { elementFromPoint: () => button },
        appWebView: { postMessage: content => { const message = JSON.parse(content); phases.push(message.phase || message.type); } },
        setTimeout: fn => { timeout = fn; },
        clearTimeout: () => { timeout = undefined; },
        vibrateSend: () => phases.push('tap'),
        voiceEnabled: true,
        dictationEnabled: true,
        submitPrompt: () => { submits++; },
    });
    const touch = { isPrimary: true, button: 0, pointerId: 1, pointerType: 'touch', detail: 1 };
    const pointer = type => handlers[type]({ ...touch, type });
    pointer('pointerdown');
    pointer('pointerup');
    button.onclick(touch);
    assert.equal(submits, 1);
    assert.deepEqual(phases, ['tap']);
    pointer('pointerdown');
    timeout();
    pointer('pointerup');
    button.onclick(touch);
    assert.equal(submits, 1);
    assert.deepEqual(phases, ['tap', 'tap', 'start', 'release']);
    pointer('pointerdown');
    timeout();
    pointer('pointercancel');
    assert.deepEqual(phases.slice(-3), ['tap', 'start', 'cancel']);
    button.onclick({ detail: 0 });
    assert.equal(submits, 2);
});

test('The drawer Voice switch persists independently and keeps Voice settings accessible', () => {
    const app = read('App.js');
    assert.match(app, /class="sidebar-footer">\s*<div class="drawer-voice-row">[\s\S]*?id="btn-tray-voice-switch"[\s\S]*?<\/div>\s*<button class="tray-action-btn" id="btn-tray-settings">/);
    assert.doesNotMatch(app, /id="btn-tray-termux"/);
    assert.match(app, /id="btn-header-termux"/);
    assert.match(app, /await sendRequest\(\{ action: 'voice_set_enabled', enabled: parsed.enabled \}\)/);
    assert.match(app, /passwordRef.current = unlockAttempt.password;\s+sendRequest\(\{ action: 'voice_set_enabled', enabled: voiceEnabledRef.current \}\)/);
    const evaluate = surface('liteBridge');
    assert.equal(evaluate("requestForWebView({ action: 'voice_set_enabled', enabled: true })"), null);
    const snippet = app.slice(app.indexOf('        const voiceSwitch ='), app.indexOf('        function refreshAgentBubbleColors()'));
    const storage = new Map();
    const messages = [];
    const switchButton = { setAttribute: (name, value) => { switchButton[name] = value; } };
    const settingsButton = {};
    const runtime = {
        document: { getElementById: id => id === 'btn-tray-voice-switch' ? switchButton : settingsButton },
        localStorage: { getItem: key => storage.get(key), setItem: (key, value) => storage.set(key, value) },
        appWebView: { postMessage: payload => { messages.push(JSON.parse(payload)); } },
        toggleDrawer: () => {},
    };
    vm.runInNewContext(snippet, { ...runtime });
    assert.equal(switchButton['aria-checked'], 'false');
    assert.deepEqual(messages.at(-1), { type: '_voice_enabled', enabled: false });
    settingsButton.onclick();
    assert.deepEqual(messages.at(-1), { type: '_voice_open' });
    switchButton.onclick();
    assert.equal(switchButton['aria-checked'], 'true');
    assert.deepEqual(messages.at(-1), { type: '_voice_enabled', enabled: true });
    vm.runInNewContext(snippet, { ...runtime });
    assert.equal(switchButton['aria-checked'], 'true');
    switchButton.onclick();
    vm.runInNewContext(snippet, { ...runtime });
    assert.equal(switchButton['aria-checked'], 'false');
});

test('Send vibration uses the WebView actuator and falls back when it rejects the pulse', () => {
    const script = read('App.js').split('    function vibrateSend')[1].split('    const soundFX')[0];
    const pulses = [], fallback = [];
    let allowed = true;
    vm.runInNewContext('function vibrateSend' + script + 'vibrateSend(); vibrateSend(true); reject(); vibrateSend(true);', {
        navigator: { vibrate: duration => { pulses.push(duration); return allowed; } },
        appWebView: { postMessage: raw => fallback.push(JSON.parse(raw)) },
        reject: () => { allowed = false; },
    });
    assert.deepEqual(pulses, [65, 160, 160]);
    assert.deepEqual(fallback, [{ type: '_send_vibration', hold: true }]);
});

test('expanded IDE folders connect nested icons and keep marks beside file actions', () => {
    const evaluate = surface('ideCsv', 'ideFileIcons', 'ideGitView', 'ideView');
    evaluate(evaluate('ideView()'));
    evaluate(`
        ideWorkspace = '/home/workspace';
        let supportedGlyph = '';
        const appearanceHasFileGlyph = glyph => glyph === supportedGlyph;
        const state = {
            path: '.', items: [{ name: 'fonts', is_dir: true }, { name: 'README.md' }, { name: '.git', is_dir: true }],
            expanded: new Set(['fonts']), children: new Map([['fonts', [{ name: 'NovaNerdFont.ttf' }]]]),
            marked: new Set(), loading: new Set(), errors: new Map(),
        };
        ideDirectory.set(ideWorkspace, state);
        renderIDEBrowser();
        const list = document.getElementById('ide-file-list');
        const [folder, branch, sibling] = list.children[1].children;
        const [file] = branch.children;
        assert.equal(document.getElementById('ide-breadcrumb').children[0].textContent, 'workspace');
        assert.equal(list.children[0].children[1].textContent, '../  home');
        assert.equal(list.children[0].dataset.hasChildren, 'true');
        assert.equal(folder.children[0].children[0].dataset.kind, 'joint');
        assert.equal(folder.children[1].attributes['aria-expanded'], 'true');
        assert.equal(folder.children[1].textContent, '📂');
        assert.equal(file.children[0].children[1].dataset.kind, 'end');
        assert.equal(file.children[1].textContent, '📄');
        supportedGlyph = ideFileGlyph('README.md');
        renderIDEFileIcon(sibling.children[1]);
        assert.equal(sibling.children[1].textContent, supportedGlyph);
        assert.notEqual(ideFileGlyph('main.cpp'), ideFileGlyph('main.c'));
        assert.equal(folder.dataset.stripe, 'false');
        assert.equal(file.dataset.stripe, 'true');
        assert.equal(sibling.dataset.stripe, 'false');
        assert.equal(list.children[1].children.length, 3);
        document.getElementById('ide-workspace-actions').onclick();
        const actions = document.getElementById('ide-actions-list');
        assert.equal(actions.children[0].textContent, gitLabel('title'));
        actions.children.find(button => button.textContent === ideLabels.show_hidden).onclick();
        assert.equal(list.children[1].children.at(-1).children[2].textContent, '.git/');
        const mark = file.children.at(-2);
        assert.equal(mark.type, 'checkbox');
        assert.equal(file.children.at(-1).textContent, '⋯');
        mark.checked = true;
        mark.onchange();
        assert.equal(state.marked.has('fonts/NovaNerdFont.ttf'), true);
        folder.children[1].onclick();
        assert.equal(state.expanded.has('fonts'), false);
        assert.equal(list.children[1].children.length, 3);
    `);
});

test('IDE Actions shares and transfers a marked mix of files and folders', () => {
    const evaluate = surface('ideCsv', 'ideFileIcons', 'ideGitView', 'ideView');
    evaluate(evaluate('ideView()'));
    evaluate(`
        ideWorkspace = '/workspace';
        const state = { path: 'source', marked: new Set(['source/folder', 'source/folder/file', 'source/readme.md']),
            children: new Map(), expanded: new Set() };
        ideDirectory.set(ideWorkspace, state);
        const open = document.getElementById('ide-workspace-actions').onclick;
        const action = key => document.getElementById('ide-actions-list').children.find(node => node.textContent === ideLabels[key]);
        open();
        assert.equal(action('paste').disabled, true);
        action('share_selected').onclick();
        assert.equal(requests.at(-1).action, 'ide_share');
        assert.deepEqual(requests.at(-1).args, [...state.marked]);
        open();
        action('cut_files').onclick();
        state.path = 'destination';
        open();
        action('paste').onclick();
        const paste = requests.at(-1);
        assert.equal(paste.action, 'ide_paste');
        assert.equal(paste.operation, 'cut');
        assert.equal(paste.path, 'destination');
        assert.deepEqual(paste.args, ['source/folder', 'source/readme.md']);
        receiveIDE({ value: paste.value, ok: true, completed: paste.args });
        assert.equal(requests.at(-1).action, 'ide_open');
        assert.equal(ideClipboard, null);
        assert.equal(state.marked.size, 0);
    `);
});

test('IDE Git keeps its own panel and hands remote credentials to native UI', () => {
    const evaluate = surface('ideCsv', 'ideFileIcons', 'ideGitView', 'ideView', 'liteBridge');
    evaluate(evaluate('ideView()'));
    evaluate(`
        ideWorkspace = '/work';
        ideDirectory.set('/work', { path: 'project' });
        openIDEGit();
        assert.equal(requests.at(-1).action, 'ide_git');
        assert.equal(requests.at(-1).path, 'project');
        receiveIDE({ ok: true, value: requests.at(-1).value, repository: true, root: '.',
            snapshot: { Branch: 'main', Remote: 'https://example.invalid/repo', Files: [
                { Path: 'edited.txt', Status: 77, Staged: false },
                { Path: 'new.txt', Status: 63, Staged: false },
                { Path: 'ready.txt', Status: 77, Staged: true },
            ] } });
        const rows = () => gitBody.children.filter(node => node.className === 'ide-git-row')
            .map(node => node.children.find(child => child.title).title);
        const filter = key => gitBody.children.flatMap(node => node.children)
            .find(node => node.textContent === gitLabel(key));
        assert.equal(filter('changed_files').attributes['aria-pressed'], 'true');
        assert.deepEqual(rows(), ['edited.txt', 'new.txt', 'ready.txt']);
        const actions = gitActions.children.map(node => node.textContent);
        assert.deepEqual(actions.slice(actions.indexOf(gitLabel('commit')), actions.indexOf(gitLabel('commit')) + 3),
            ['commit', 'stage_all', 'unstage_all'].map(gitLabel));
        assert.equal(filter('all_files'), undefined);
        filter('staged').onclick();
        assert.deepEqual(rows(), ['ready.txt']);
        filter('unstaged').onclick();
        assert.deepEqual(rows(), ['edited.txt', 'new.txt']);
        assert.equal(gitTabs.children.length, 4);
        gitTabs.children[3].onclick();
        assert.ok(gitBody.children.some(node => node.textContent === 'https://example.invalid/repo'));
        gitBody.children.find(node => node.textContent === gitLabel('push')).onclick();
        assert.match(document.getElementById('ide-confirm-text').textContent, /example.invalid/);
        dismissIDEConfirm();
        gitView.snapshot.ManagedRemote = true;
        renderIDEGit();
        assert.ok(!gitBody.children.some(node => node.textContent?.includes('example.invalid')));
        gitBody.children.find(node => node.textContent === gitLabel('push')).onclick();
        assert.match(document.getElementById('ide-confirm-text').textContent, /origin/);
        assert.doesNotMatch(document.getElementById('ide-confirm-text').textContent, /example.invalid/);
        dismissIDEConfirm();
        gitBody.children.find(node => node.textContent === 'Configure origin').onclick();
        receiveIDE({ ok: true, value: requests.at(-1).value,
            remote: { url: 'https://example.invalid/repo', has_pat: true } });
        assert.equal(notifications.at(-1).type, '_ide_git_remote_form');
        assert.equal(notifications.at(-1).remote.has_pat, true);
        assert.equal(notifications.at(-1).remote.pat, undefined);
        assert.deepEqual(webEvents({ type: 'response', action: 'ide_git', ok: true, pending: true }), []);
        const failed = webEvents({ type: 'response', action: 'ide_git', ok: false,
            code: 'ide_git_unlaunchable', detail: 'sensitive Git diagnostic' })[0];
        assert.match(failed.error, /Android could not run it/);
        assert.equal(failed.detail, undefined);
        document.getElementById('ide-git-back').onclick();
        assert.equal(gitPanel.hidden, true);
    `);
});

test('IDE Git expands nested status rows and shows committed paths as tracked', () => {
    const evaluate = surface('ideCsv', 'ideFileIcons', 'ideGitView', 'ideView');
    evaluate(evaluate('ideView()'));
    evaluate(`
        ideWorkspace = '/work';
        openIDEGit();
        const snapshot = { Branch: 'main', Files: [
            { Path: 'src/edited.txt', Status: 77, Staged: false },
            { Path: 'src/nested/new.txt', Status: 63, Staged: false },
        ] };
        const receive = data => receiveIDE({ ok: true, value: requests.at(-1).value, repository: true, root: '.', snapshot, ...data });
        receive();
        const find = (test, node = gitBody) => test(node) ? node : node.children.map(child => find(test, child)).find(Boolean);
        const button = title => find(node => node.title === title);
        const row = status => find(node => node.dataset.status === status);
        assert.equal(button('src').attributes['aria-expanded'], 'false');
        assert.equal(row('modified'), undefined);
        button('src').onclick();
        assert.equal(row('modified').children.find(node => node.title).title, 'src/edited.txt');
        button('src/nested').onclick();
        assert.equal(row('untracked').children.find(node => node.title).title, 'src/nested/new.txt');
        find(node => node.textContent === gitLabel('tracked_files')).onclick();
        assert.equal(requests.at(-1).git.tracked, true);
        receive({ tracked: ['src/edited.txt', 'src/clean.txt'] });
        assert.equal(button('src/clean.txt').textContent, 'clean.txt');
        assert.equal(row('untracked'), undefined);
    `);
});

test('IDE Git can save a repository identity while keeping the commit draft', () => {
    const evaluate = surface('ideCsv', 'ideFileIcons', 'ideGitView', 'ideView', 'liteBridge');
    evaluate(evaluate('ideView()'));
    evaluate(`
        ideWorkspace = '/work';
        openIDEGit();
        receiveIDE({ ok: true, value: requests.at(-1).value, repository: true, root: '.', snapshot: { Files: [] } });
        gitForm('commit', 'commit_message', 'Keep this draft');
        gitBody.children[0].onsubmit({ preventDefault() {} });
        receiveIDE({ ...webEvents({ type:'response', action:'ide_git', ok:false, code:'ide_git_author_required',
            value:requests.at(-1).value })[0] });
        assert.match(gitNotice.textContent, /Git needs an author name and email/);
        gitActions.children[0].onclick();
        const form = gitBody.children[0];
        const inputs = form.children.filter(child => child.id?.startsWith('ide-git-author_'));
        inputs[0].value = 'Test Author'; inputs[0].oninput();
        inputs[1].value = 'test@example.invalid'; inputs[1].oninput();
        form.onsubmit({ preventDefault() {} });
        const request = requests.at(-1);
        assert.equal(request.operation, 'set_author');
        assert.equal(request.git.author_email, 'test@example.invalid');
        receiveIDE({ ok:true, value:request.value });
        assert.equal(gitView.form.value, 'Keep this draft');
        assert.equal(gitView.authorForm, null);
    `);
});

test('browser OAuth opens the loopback URL without asking for a device code', () => {
    const evaluate = surface('liteBridge');
    evaluate(`
        const local = { type: 'oauth_prompt', url: 'http://localhost:1455/login', user_code: '' };
        const [form] = webEvents(local);
        assert.equal(form.status, 'pending');
        assert.equal(form.url, local.url);
        assert.equal(form.message, uiText('mobile_please_complete_sign_in_in_your_browser'));

        const [chat] = webEvents({ ...local, in_chat: true });
        assert.equal(chat.type, 'oauth_browser');
        for (const ok of [true, false]) {
            const result = { type: 'oauth_result', ok, in_chat: true };
            assert.equal(webEvents(result)[0].type, 'oauth_chat_result');
            assert.equal(webEvents(result)[0].ok, ok);
            assert.equal(webEvents({ ...result, in_chat: false })[0].type, 'chatgpt_oauth_status');
        }
        assert.equal(chat.url, local.url);

        const [device] = webEvents({ ...local, user_code: 'ABCD-1234', in_chat: true });
        assert.equal(device.type, 'oauth_code');
        assert.match(device.message, /ABCD-1234/);
    `);
});

test('chat switches refresh the composer with the default agent and Safe mode', () => {
    const evaluate = surface('liteBridge');
    evaluate(`
        const status = { active_agent: 'Default', default_agent: 'Default', mode: 'PLAN',
            agents: [{ name: 'Default', color: '#ff0000' }, { name: 'Other' }] };
        for (const [action, cleared, noMemory] of [
            ['clear_all', undefined, false], ['clear_all', true, true],
            ['input', true, false], ['input', true, true], ['switch_team', true, false],
        ]) {
            const result = webEvents({ type: 'response', action, ok: true, cleared, status: { ...status, is_nomem: noMemory } });
            assert.deepEqual(result.map(event => event.type), ['clear_chat', 'init', 'status_bar']);
            assert.equal(result[0].is_nomem, noMemory);
            assert.equal(result[1].active_agent, 'Default');
            assert.equal(result[1].agents[0].color, '#ff0000');
            assert.equal(result[2].mode, 'PLAN');
        }
        const restored = webEvents({ type: 'response', action: 'load_session', ok: true, status,
            messages: [{ role: 'agent', header: 'Other', content: 'Saved answer' }] });
        assert.deepEqual(restored.map(event => event.type), ['clear_chat', 'media_workspace', 'message_block', 'init', 'status_bar']);
        assert.equal(restored[2].header, 'Other');
        assert.equal(restored[2].silent, true);
        assert.equal(restored[4].agent, 'Default');
        assert.equal(restored[4].mode, 'PLAN');
        assert.deepEqual(webEvents({ type: 'response', action: 'input', ok: true, status: {} })
            .map(event => event.type), ['status_bar']);
        assert.deepEqual(webEvents({ type: 'response', action: 'clear_all', ok: false, code: 'engine_busy' })
            .map(event => event.type), ['notice']);
    `);
});

test('composer holds a fixed send slot and labels nomem through the CSV', () => {
    const source = read('App.js');
    assert.match(source, /grid-template-columns: auto minmax\(0, 1fr\) 30px;\s*grid-template-rows: 30px;/);
    assert.match(source, /id="status-nomem-badge"[^<]+<\/span>\s*<\/div>\s*<button class="send-btn"/);
    assert.match(source, /#cfg-agent-base-url \{ grid-area: 2 \/ 1; \}\s*#cfg-agent-api-key, #btn-chatgpt-auth \{ grid-area: 2 \/ 2; \}/);
    for (const locale of ['en', 'bn', 'hi']) assert.equal(catalog[locale].mobile_lite_nomem_pill, 'nomem');
});

test('Teams shows presence as a placeholder and only submits newly entered credentials', () => {
    const evaluate = surface('liteBridge');
    const app = read('App.js');
    const editor = app.slice(app.indexOf('        const teamFields ='), app.indexOf('        const btnDelUnregister'));
    evaluate(`let editingTeamPath = "/teams/example", teamEditSequence = 0, teamCredentialPresence = {};
        const cachedTeams = [];
        const renderTeamsUI = data => { editingTeamPath = data.editing_team?.path || null; };
        document.getElementById('team-name-input').focus = () => {};
    `);
    evaluate(editor.replace(/\$\{scriptText\("([^"]+)"\)\}/g, (_, id) => JSON.stringify(catalog.en[id])));
    evaluate(`
        const token = document.getElementById('team-GitPAT');
        resetTeamSecrets({ git_pat_:true });
        assert.equal(token.value, '');
        assert.equal(token.placeholder, '********');
        document.getElementById('team-name-input').value = 'Example';
        document.getElementById('team-folder-input').value = '/teams/new-location';
        document.getElementById('team-identity').defaultValue = '';
        submitTeam('save_team');
        const review = requests.at(-1);
        assert.equal(review.action, 'check_team_folder');
        assert.equal(review.team_form, undefined);
        const preview = (request, mode) => finishFolderReview(webEvents({
            type:'response', action:request.action, value:request.value, ok:true,
            folder_mode:mode, path:request.path, source_path:request.source_path
        })[0]);
        preview(review,'rebind');
        assert.equal(document.getElementById('team-folder-confirm').textContent, catalog.en.mobile_team_rebind);
        document.getElementById('team-folder-cancel').onclick();
        document.getElementById('team-folder-confirm').onclick();
        assert.equal(requests.at(-1),review);
        submitTeam('save_team');
        preview(requests.at(-1),'move');
        assert.equal(document.getElementById('team-folder-confirm').textContent, catalog.en.mobile_team_move);
        document.getElementById('team-folder-confirm').onclick();
        assert.equal(requests.at(-1).operation, 'move');
        assert.equal(requests.at(-1).team_form.GitPAT, undefined);
        assert.equal(requests.at(-1).source_path, '/teams/example');
        assert.equal(requests.at(-1).path, '/teams/new-location');
        document.getElementById('team-folder-input').value = editingTeamPath;
        token.value = 'replacement-token';
        submitTeam('save_team');
        assert.equal(requests.at(-1).team_form.GitPAT, 'replacement-token');
        assert.equal(token.value, '');
        const remote = document.getElementById('team-Remote');
        remote.value = 'https://example.test/public.git';
        token.value = 'private-value';
        submitTeam('save_team');
        const probe = requests.at(-1);
        assert.equal(probe.action, 'check_team_access');
        assert.ok(!JSON.stringify(probe).includes(token.value));
        const answer = (request, code) => finishTeamAccess(webEvents({
            type:'response', action:request.action, value:request.value, ok:false, code
        })[0]);
        answer(probe, 'team_repo_public');
        const proceed = document.getElementById('team-relay-continue');
        assert.equal(proceed.hidden, true);
        proceed.onclick();
        assert.equal(requests.at(-1), probe);
        remote.value = 'https://example.test/private.git';
        document.getElementById('team-Relay').value = 'https://example.test/relay.git';
        submitTeam('save_team');
        answer(probe, 'relay_repo_public');
        assert.equal(proceed.hidden, true);
        answer(requests.at(-1), 'relay_repo_public');
        assert.equal(proceed.hidden, false);
        proceed.onclick();
        assert.equal(requests.at(-1).team_form.AllowPublicRelay, true);
        assert.equal(requests.at(-1).team_form.GitPAT, 'private-value');
        assert.equal(token.value, '');
        document.getElementById('btn-add-team').onclick();
        submitTeam('save_team');
        assert.equal(requests.at(-1).source_path, '');
        remote.value = 'https://example.test/team.git';
        submitTeam('save_team');
        finishTeamAccess({value:requests.at(-1).value});
        assert.equal(requests.at(-1).action,'save_team');
        assert.equal(requests.at(-1).team_form.Remote,'https://example.test/team.git');
        remote.value = 'https://example.test/team.git';
        document.getElementById('btn-team-restore').onclick();
        finishTeamAccess({value:requests.at(-1).value});
        assert.equal(requests.at(-1).action,'restore_team');
        const reply = webEvents({type:'response', action:'team_operation',
            ok:false, code:'team_operation_failed', detail:'replacement-token'});
        assert.equal(reply[0].type, 'teams_data');
        assert.ok(reply[0].error);
        assert.ok(!JSON.stringify(reply).includes('replacement-token'));
        const [roster] = webEvents({type:'response',action:'team_operation',operation:'peers',
            ok:true,editing_team:{peers:['Terminal']}});
        assert.equal(roster.operation,'peers');
        assert.equal(roster.editing_team.peers[0],'Terminal');
        for (const code of ['relay_refresh_failed','relay_publish_failed']) {
            const [failed] = webEvents({type:'response',action:'team_operation',ok:false,code,detail:'replacement-token'});
            assert.ok(failed.error);
            assert.ok(!JSON.stringify(failed).includes('replacement-token'));
        }
    `);
});

test('response summaries attach to the finishing agent and worker activity stays with its dispatch', () => {
    const evaluate = surface('chatActivity');
    const source = evaluate('chatActivity()');
    evaluate(source.slice(source.indexOf('const responseTurns'), source.indexOf('function clockText')));
    evaluate(source.slice(source.indexOf('function beginToolRow'), source.indexOf('function showTerminalOutput')));
    evaluate(`
        const isChatFollowing = () => false;
        const isTerminalTool = () => false, pendingToolRows = new Map();
        const markToolRunning = () => {}, renderEditPreview = () => {};
        const makeToolRow = () => ({row:new Element(), output:new Element(), diff:{hasChildNodes:()=>false}});
        for (const agent of ['Rita','Ben']) recordTurn({agent, at:100, show:true});
        const bubble = new Element();
        Object.assign(responseTurns.get('Rita'), {response:{isConnected:true, closest:()=>bubble}, count:2, toolTime:700});
        recordTurn({agent:'Rita', at:1200, show:false});
        assert.deepEqual(bubble.children[0].children.map(item => item.textContent), ['◇ done in 1.1s','◇ 2 tool calls in 0.7s']);
        responseTurns.get('Ben').response = {isConnected:true, closest:()=>bubble};
        recordTurn({agent:'Ben', at:1100, show:false});
        assert.deepEqual(bubble.children[1].children.map(item => item.textContent), ['◇ done in 1.0s']);
        const tool_name = 'dispatch_subagent', agent = 'Ben';
        beginToolRow({agent,tool_name,arguments:{tasks:[{task_description:'one'},{task_description:'two'}]}});
        const entry = pendingToolRows.get(JSON.stringify([agent, tool_name]))[0];
        assert.equal(entry.row.children[0].children.length, 2);
        workerToolProgress({agent, tool_name:'read'});
        assert.equal(entry.workerProgress.children[0].textContent, 'Subagent tool: read');
        const toolDisplayName = name => name;
        updateSubagentProgress({ agent, worker: 'worker-1', worker_progress_id: '1', phase: 'queued', remaining: 82 });
        updateSubagentProgress({ agent, worker: 'worker-2', worker_progress_id: '2', phase: 'queued', remaining: 75 });
        updateSubagentProgress({ agent, worker: 'worker-2', worker_progress_id: '2', phase: 'reporting', remaining: 10 });
        assert.equal(entry.workerProgressRows.get('1').row.textContent, 'worker-1 · Queued · 82% context left');
        assert.equal(entry.workerProgressRows.get('2').row.textContent, 'worker-2 · Reporting · 10% context left');
        updateSubagentProgress({ agent, worker: 'worker-2', worker_progress_id: '2', phase: 'done', remaining: 0 });
        assert.equal(entry.workers[1].indicator.textContent, '✓');

    `);
});

test('adjacent tool calls group on replay and YouTube follows chat visibility', () => {
    const evaluate = surface('chatActivity', 'liteBridge');
    evaluate(`
        Object.defineProperty(Element.prototype, 'lastElementChild', { get() { return this.children.at(-1); } });
        for (const [key, offset] of [['previousElementSibling', -1], ['nextElementSibling', 1]]) {
            Object.defineProperty(Element.prototype, key, { get() {
                const siblings = this.parentElement?.children;
                return siblings?.[siblings.indexOf(this) + offset];
            } });
        }
        Element.prototype.remove = function () {
            const siblings = this.parentElement?.children;
            if (siblings) siblings.splice(siblings.indexOf(this), 1);
            this.parentElement = null;
        };
        Element.prototype.appendChild = function (child) {
            child.remove();
            child.parentElement = this;
            this.children.push(child);
            return child;
        };
        Element.prototype.prepend = function (child) { this.children.unshift(child); child.parentElement = this; };
        Element.prototype.before = function (child) {
            const parent = this.parentElement;
            child.remove();
            parent.children.splice(parent.children.indexOf(this), 0, child);
            child.parentElement = parent;
        };
        Element.prototype.replaceChildren = function (...children) {
            for (const child of [...this.children]) child.remove();
            for (const child of children) this.appendChild(child);
        };
        Element.prototype.hasChildNodes = function () { return !!this.children.length; };
        const isChatFollowing = () => false, getAgentColor = () => '#123456';
        const canEmbedYouTube = true;
        const documentEvents = {};
        document.addEventListener = (name, fn) => { documentEvents[name] = fn; };
        Element.prototype.scrollIntoView = () => {};
        let youtubeIntersections;
        const IntersectionObserver = class {
            constructor(notify) { youtubeIntersections = notify; }
            observe() {}
            unobserve() {}
            disconnect() {}
        };
        const imagePath = { test: () => false };
        const toolPDFPath = () => '', appendChatImages = () => {}, hideTerminal = () => {};
        const extractChatImages = text => ({ text, images: [] });
        window.getSelection = () => null;
        const clearInterval = clearTimeout;
    `);
    const source = evaluate('chatActivity()');
    evaluate(source.slice(0, source.indexOf('function activityText')) + source.slice(source.indexOf('function diffRows')));
    evaluate(`
        function call(query, agent = 'Rita', tool = 'search_web') {
            return { type:'tool_call', agent, tool_name:tool, arguments:{ query } };
        }
        function result(summary, agent = 'Rita', tool = 'search_web') {
            return { type:'tool_result', agent, tool_name:tool, summary };
        }
        function touch(target, heading, hold) {
            heading.closest = () => heading;
            const pointer = { target: heading, pointerId: 1, pointerType:'touch', detail:1, button:0, clientX:20, clientY:20 };
            target.onpointerdown(pointer);
            if (hold) [...timers.values()].at(-1)();
            target.onpointerup(pointer);
            target.onclick(pointer);
        }
        function checkGroup(group, count, failed = 0) {
            assert.equal(group.row.dataset.level, 'compact');
            assert.equal(group.summary.textContent, count + ' searches attempted, ' + (count - failed) + ' succeeded');
            assert.deepEqual(group.entries.map(entry => entry.heading.children[0].textContent),
                Array.from({ length: count }, (_, index) => String(index + 1) + '.'));
        }
        const preview = new Element('div');
        const lines = Array.from({ length: 24 }, (_, index) => 'line ' + (index + 1));
        showToolOutput(preview, lines.join('\\n'));
        assert.equal(preview.children[0].children[1].textContent, 'line 15');
        assert.equal(preview.children[0].children.at(-1).textContent, 'line 24');
        assert.equal(preview.children[1].textContent, lines.join('\\n'));
        const terminal = { media:new Element('div'), output:new Element('div'), tail:new Element('div') };
        showTerminalOutput(terminal, lines.join('\\n'));
        assert.equal(terminal.tail.textContent, 'line 24');
        recordTurn({ agent:'Rita', show:true });
        beginToolRow(call('one'));
        finishToolRow(result('first'));
        beginToolRow(call('two'));
        beginToolRow(call('three'));
        assert.equal(chatContainer.children.length, 3);
        const waiting = toolRowEntries.get(chatContainer.children[1]);
        setToolStatus(waiting, 'waiting', 'Needs approval');
        assert.equal(waiting.row.dataset.state, 'waiting');
        assert.equal(chatContainer.children.length, 3);
        finishToolRow(result('second'));
        const group = toolGroups.get(chatContainer.children[0]);
        checkGroup(group, 2);
        assert.equal(chatContainer.children.length, 2);
        assert.equal(chatContainer.lastElementChild.dataset.state, 'running');
        finishToolRow(result('third'));
        checkGroup(group, 3);
        assert.equal(chatContainer.children.length, 1);
        assert.equal(group.row.dataset.state, 'success');
        assert.equal(group.entries[2].output.textContent, 'Search successful');
        assert.deepEqual(group.entries[2].result, { name: "search_web" });
        beginToolRow(call('failed'));
        finishToolRow(result('Search failed: HTTP 502 with private provider details'));
        beginToolRow(call('after error'));
        finishToolRow(result('after error'));
        assert.equal(chatContainer.children.length, 1);
        checkGroup(group, 5, 1);
        assert.equal(group.row.dataset.state, 'error');
        assert.equal(group.entries[3].row.dataset.state, 'error');
        assert.equal(group.entries[4].row.dataset.state, 'success');
        touch(group.heading, group.heading, false);
        assert.equal(group.row.dataset.level, 'compact');
        touch(group.heading, group.heading, true);
        assert.equal(group.row.dataset.level, 'preview');
        assert.ok(group.entries.every(entry => entry.row.dataset.level === 'preview'));
        touch(group.heading, group.heading, true);
        assert.equal(group.row.dataset.level, 'full');
        assert.equal(group.entries[3].output.textContent, 'Search failed');
        assert.equal(group.entries[2].output.textContent, 'Search successful');
        assert.equal(requests.some(request => request.action === 'get_tool_output'), false);
        touch(group.heading, group.heading, true);
        assert.equal(group.row.dataset.level, 'full');
        touch(group.heading, group.heading, false);
        assert.equal(group.row.dataset.level, 'preview');
        touch(group.entries[1].row, group.entries[1].heading, true);
        assert.equal(group.entries[1].row.dataset.level, 'full');
        assert.equal(group.entries[0].row.dataset.level, 'preview');
        touch(group.entries[1].row, group.entries[1].heading, false);
        assert.equal(group.entries[1].row.dataset.level, 'preview');
        touch(group.heading, group.heading, false);
        checkGroup(group, 5, 1);
        const nextTurn = result('next turn');
        recordTurn({ agent:'Rita', show:true });
        finishToolRow(nextTurn);
        assert.equal(chatContainer.children.length, 2);

        const bash = [];
        for (let i = 1; i <= 13; i++) {
            bash.push(call('', 'Rita', 'run_terminal_command'), result(i <= 2 ? 'EXIT_ERROR: example' : 'OUTPUT: command output',
                'Rita', 'run_terminal_command'));
        }
        const loaded = webEvents({ type:'response', action:'load_session', ok:true, status:{ workspace:'/tmp' },
            messages:[call('saved one'),result('one'),call('saved two'),result('two'),
                call('file', 'Rita', 'read'),result('file contents', 'Rita', 'read'),
                call('saved three'),result('three'),call('other agent', 'Ben'),result('other', 'Ben'),
                { role:'agent', header:'Ben', content:'a reply' }, call('after reply','Ben'),result('after','Ben'), ...bash] });
        for (const item of loaded) {
            if (item.type === 'clear_chat') {
                clearLiteActivity();
                chatContainer.replaceChildren();
            } else if (item.type === 'tool_call') beginToolRow(item);
            else if (item.type === 'tool_result') finishToolRow(item);
            else if (item.type === 'message_block') chatContainer.appendChild(new Element());
        }
        assert.equal(chatContainer.children.length, 7);
        const saved = toolGroups.get(chatContainer.children[0]);
        checkGroup(saved, 2);
        assert.equal(saved.timer.textContent, '');
        assert.ok(saved.entries.every(entry => !entry.startedAt));
        assert.ok(saved.entries.every(entry => entry.output.textContent === 'Search successful'));
        assert.ok(chatContainer.children.slice(1, -1).every(row => !toolGroups.has(row)));
        const bashGroup = toolGroups.get(chatContainer.lastElementChild);
        assert.equal(bashGroup.summary.textContent, 'ran 13 Bash, 2 failed');
        assert.equal(bashGroup.entries.filter(entry => entry.row.dataset.state === 'error').length, 2);
        touch(saved.heading, saved.heading, true);
        touch(saved.heading, saved.heading, true);
        assert.equal(saved.entries[1].output.textContent, 'Search successful');
        touch(saved.heading, saved.heading, false);
        assert.equal(saved.row.dataset.level, 'preview');

        const youtube = 'mcp_federaide_app_show_youtube_1234567890abcdef12345678';
        const video = result('[YouTube Video: 7MFKy7DJsCY]', 'Rita', youtube);
        finishToolRow(video);
        const live = toolRowEntries.get(chatContainer.lastElementChild);
        setToolLevel(live, 'compact');
        const player = live.media.children.at(-1);
        player.clientWidth = 320;
        assert.equal(live.media.children[0].href, 'https://www.youtube.com/watch?v=7MFKy7DJsCY');
        youtubeIntersections([{ target: player, intersectionRatio: .4 }]);
        assert.equal(player.children.length, 0);
        youtubeIntersections([{ target: player, intersectionRatio: .8 }]);
        assert.equal(player.children[0].src, 'https://www.youtube-nocookie.com/embed/7MFKy7DJsCY?playsinline=1&autoplay=1');
        document.visibilityState = 'hidden';
        documentEvents.visibilitychange();
        assert.equal(player.children.length, 0);
        document.visibilityState = 'visible';
        finishToolRow({ ...video, silent: true });
        const replay = toolRowEntries.get(chatContainer.lastElementChild);
        setToolLevel(replay, 'compact');
        const replayViewport = replay.media.children.at(-1);
        replayViewport.clientWidth = 320;
        youtubeIntersections([{ target: replayViewport, intersectionRatio: .8 }]);
        assert.match(replayViewport.children[0].src, /autoplay=0$/);
        assert.equal(replay.group, undefined);
    `);
});

test('agent editor clears save status on reply and reopen in add and manage modes', () => {
    const app = read('App.js');
    const evaluate = surface('onboardingPersonas');
    evaluate(evaluate('onboardingPersonaCode()'));
    const script = (start, end) => app.slice(app.indexOf(start), app.indexOf(end, app.indexOf(start)))
        .replace(/\$\{scriptText\((['"])([^'"]+)\1\)\}/g, (_, quote, key) => JSON.stringify(catalog.en[key]))
        .replace(/\$\{htmlText\("([^"]+)"\)\}/g, (_, key) => catalog.en[key]);
    assert.match(app, /btnManageAgentsDropdown\.onclick[\s\S]*?openAgentConfig\(undefined, 'add'\)/);
    assert.doesNotMatch(app, /id="btn-save-as-new"/);
    evaluate(`let requestedAgentName = '', lastAgentData = {name:'Rita'}, activeAgentName = 'Rita';
        const cachedAgents = [lastAgentData], lastAllTools = [], lastMCPTools = {}, lastActiveSkills = [];
        function populateAgentModal(agent) {
            lastAgentData = agent;
            for (const field of ['name', 'color', 'backstory', 'pronouns']) {
                document.getElementById('cfg-agent-' + field).value = agent[field] || '';
            }
        }
        const closeAppearance = () => {};
        document.querySelectorAll = () => [];
        const status = document.getElementById('cfg-agent-status-msg');
        Object.defineProperty(status, 'textContent', {
            set(value) { this.innerHTML = value; },
        });
    `);
    evaluate(script('let agentEditorMode', 'function updateAuthButtonVisibility'));
    evaluate(script("document.getElementById('btn-save-agent').onclick", 'const globalSettingFields'));
    evaluate('function saveReply(msg) { switch (msg.type) {' +
        script('case "agent_save_status":', 'case "appearance_google_fonts":') + '} }');
    evaluate(`
        const save = document.getElementById('btn-save-agent');
        Object.assign(document.getElementById('cfg-agent-reasoning'), {value:'xhigh', reportValidity:() => true});
        document.getElementById('cfg-agent-timeout').valueAsNumber = 900;
        document.getElementById('cfg-agent-affect-history').value = 'persistent';
        document.getElementById('cfg-agent-affect-position').value = 'suffix';
        const del = document.getElementById('btn-delete-agent');
        for (const adding of [true, false]) {
            status.innerHTML = 'old save status';
            openAgentConfig('Rita', adding ? 'add' : undefined);
            assert.equal(status.innerHTML, '');
            assert.equal(save.innerText, adding ? catalog.en.mobile_save_as_new : catalog.en.mobile_save_changes);
            assert.equal(del.hidden, adding);
            const initial = lastAgentData;
            assert.equal(requests.at(-1).name, 'Rita');
            if (adding) {
                assert.notEqual(initial.name, 'Rita');
                assert.notEqual(initial.color, '#BD93F9');
                document.getElementById('cfg-agent-name').value = 'New agent';
            }
            receiveAgentConfig({ data: { name: 'Rita', color: '#BD93F9', pronouns: 'she/her', backstory: 'Template', model: 'example-model' } });
            assert.equal(lastAgentData.model, 'example-model');
            assert.equal(lastAgentData.name, adding ? 'New agent' : 'Rita');
            if (adding) {
                assert.equal(lastAgentData.color, initial.color);
                assert.equal(lastAgentData.backstory, initial.backstory);
                assert.equal(lastAgentData.pronouns, initial.pronouns);
            }
            save.onclick();
            assert.equal(requests.at(-1).action, 'save_agent_data');
            assert.equal(requests.at(-1).is_new, adding);
            assert.equal(requests.at(-1).fields.reasoning_effort,'xhigh');
            assert.equal(requests.at(-1).fields.affect_history,'persistent');
            assert.equal(requests.at(-1).fields.affect_position,'suffix');
            assert.equal(requests.at(-1).fields.timeout_seconds,adding ? undefined : 900);
            assert.ok(status.innerHTML.includes(catalog.en.mobile_saving_agent_settings));
            saveReply({ type: 'agent_save_status', status: adding ? 'success' : 'failed', error: 'connection failed' });
            assert.equal(status.innerHTML, '');
            assert.equal(save.disabled, false);
            if (!adding) assert.ok(notifications.at(-1).includes('connection failed'));
        }
        const onboardModal = document.getElementById('onboarding-modal');
        const onboardStatus = document.getElementById('onboard-status-msg');
        onboardModal.style.display = 'flex';
        saveReply({ type: 'agent_save_status', status: 'failed', error: 'onboarding failed' });
        assert.ok(onboardStatus.textContent.includes('onboarding failed'));
        saveReply({ type: 'agent_save_status', status: 'success' });
        assert.equal(onboardStatus.textContent, '');
    `);
});

test('only the emotions checkbox groups opt into dropdown alignment', () => {
    const app = read('App.js');
    const groups = [...app.matchAll(/<div class="checkbox-group emotions-control">\s*<input type="checkbox"(?: checked)? id="([^"]+)"/g)];
    assert.deepEqual(groups.map(match => match[1]), ['onboard-emotions', 'cfg-agent-emotions']);
    assert.match(app, /\.form-row > \.emotions-control\s*\{[^}]*align-self:\s*end/);
});

test('agent identity fields stay together and RGB sliders update the saved color and preview', () => {
    const app = read('App.js');
    const evaluate = surface('rgbPicker');
    for (const prefix of ['cfg-agent', 'onboard']) {
        const fields = ['name', 'color', 'backstory', 'pronouns', 'model'].map(field =>
            app.indexOf(field === 'color' ? "rgbPicker('" + prefix + "-color'" : 'id="' + prefix + '-' + field + '"'));
        assert.ok(fields.every((at, index) => at >= 0 && (!index || fields[index - 1] < at)));
    }
    assert.equal((app.match(/\$\{rgbPicker\('/g) || []).length, 3);
    evaluate(evaluate('rgbPickerCode'));
    evaluate(`
        const field = document.getElementById('cfg-user-color');
        const patch = new Element(), sliders = [new Element(),new Element(),new Element()];
        const outputs = sliders.map(() => new Element());
        field.dataset.default = '#dda0dd';
        field.parentElement = {querySelector:()=>patch, querySelectorAll:s=>s==='output' ? outputs : sliders};
        field.value = '#10a0ef';
        syncRGBPicker('cfg-user-color');
        assert.deepEqual(sliders.map(s=>s.value), ['16','160','239']);
        sliders[1].value = '255';
        sliders[1].oninput();
        assert.equal(field.value, '#10ffef');
        assert.equal(patch.style.backgroundColor, field.value);
        assert.deepEqual(outputs.map(o=>o.value), ['16','255','239']);
        field.value = '';
        syncRGBPicker('cfg-user-color');
        assert.equal(patch.style.backgroundColor, '#dda0dd');
    `);
});

test('embedding and memory commands expose settings, report progress, and keep the key native', () => {
    const evaluate = surface('liteCommands', 'liteBridge');
    evaluate(`
        const setAppearanceTheme = () => {};
        const openedTabs = [];
        const openAppearance = tab => openedTabs.push(tab);
        const globalSettingFields = { embedding_provider: 'cfg-embedding-provider', embedding_model: 'cfg-embedding-model',
            embedding_base_url: 'cfg-embedding-url' };
        const card = document.getElementById('embedding-progress');
        card.firstElementChild = new Element();
        card.lastElementChild = new Element();
        card.lastElementChild.removeAttribute = () => { delete card.lastElementChild.value; };
    `);
    evaluate(evaluate('liteCommands()'));
    evaluate(`
        const run = (name, arg = '') => slashCommands.find(([names]) => names.includes(name))[2](arg);
        assert.ok(slashSuggestions('/settings u').matches.some(item => item.match === 'ui '));
        run('/settings', 'ui');
        assert.equal(run('/settings', 'fonts'), false);
        assert.deepEqual(openedTabs, ['ui']);
        assert.ok(slashSuggestions('/settings embedding_model sentence').matches.some(
            item => item.match === 'sentence-transformers/all-MiniLM-L6-v2 '));
        assert.ok(slashSuggestions('/reindex_memory ').matches.some(item => item.match === 'fresh '));
        run('/settings', 'embedding_base_url default');
        run('/download_embedding');
        run('/reindex_memory', 'fresh');
        run('/compress');
        assert.deepEqual(requests, [
            { action: 'save_global_settings', settings: { embedding_base_url: '' } },
            { action: 'download_embedding', operation: '' },
            { action: 'reindex_memory', operation: 'fresh' },
            { action: 'compress' },
        ]);
        run('/settings', 'embedding_api_key');
        assert.equal(notifications.at(-1).type, '_embedding_key_form');
        assert.equal(run('/settings', 'embedding_api_key secret'), false);
        assert.equal(requestForWebView({ action: 'save_embedding_key', text: 'secret' }), null);
        const model = 'sentence-transformers/all-MiniLM-L6-v2';
        receiveEmbeddingProgress({ type: 'embedding_prepare', active: true, model });
        receiveEmbeddingProgress({ type: 'embedding_download', model, file: 'pytorch_model.bin',
            index: 2, files: 4, total: 300, bytes: 150 });
        assert.equal(card.hidden, false);
        assert.equal(card.lastElementChild.value, 150);
        assert.match(card.firstElementChild.textContent, /50%/);
        receiveEmbeddingProgress({ type: 'embedding_download', model, done: true });
        assert.equal(card.hidden, false);
        assert.equal(card.lastElementChild.value, undefined);
        receiveEmbeddingProgress({ type: 'embedding_prepare', model, active: false });
        assert.equal(card.hidden, true);
        assert.match(notifications.at(-1), /ready for semantic search/);
    `);
});

test('slash menu only registers canonical commands for retired aliases', () => {
    const evaluate = surface('liteCommands');
    evaluate('const setAppearanceTheme = () => {};');
    evaluate(evaluate('liteCommands()'));
    evaluate(`
        const names = slashCommands.flatMap(([aliases]) => aliases);
        for (const old of ['/clear', '/clear_all', '/clear_nomem', '/edit_agent', '/edit_agents', '/select_agent', '/exit', '/reindex_memories', '/teams', '/sessions', '/inner_life', '/full']) {
            assert.ok(!names.includes(old), old);
        }
        for (const name of ['/new', '/new_nomem', '/edit', '/select']) assert.ok(names.includes(name), name);
    `);
});

test('agent slash commands offer localized yes and no and save booleans', () => {
    for (const language of ['en', 'bn', 'hi']) {
        const evaluate = surface('liteCommands');
        evaluate(`
            setUILanguage(${JSON.stringify(language)});
            const setAppearanceTheme = () => {};
            const cachedAgents = [{ name: 'Rita', model: 'model' }];
            const activeAgentName = 'Mira';
        `);
        evaluate(evaluate('liteCommands()'));
        evaluate(`
            const language = ${JSON.stringify(language)};
            for (const [key, description] of [
                ['enable_emotions', 'emotions'], ['enable_streaming', 'streaming'],
                ['use_backup', 'backup'], ['disable_all_tools', 'disable_tools'], ['is_capable_vision', 'vision'],
            ]) {
                const command = 'Rita ' + key + ' ';
                const matches = slashSuggestions('/edit ' + command).matches;
                const values = key === 'enable_streaming' ? ['default ', 'yes ', 'no '] : ['yes ', 'no '];
                assert.deepEqual(matches.map(item => item.match), values);
                for (const [token, value] of [['yes', true], ['no', false]]) {
                    const descriptionText = catalog[language]['command_' + description + '_' + token];
                    assert.ok(descriptionText);
                    assert.equal(matches.find(item => item.match === token + ' ').desc, descriptionText);
                    editAgentFromCommand(command + token);
                    assert.deepEqual(requests.at(-1), {
                        action: 'patch_agent_settings', fields: { name: 'Rita', [key]: value },
                    });
                }
            }
            editAgentFromCommand('enable_streaming default');
            assert.equal(requests.at(-1).fields.enable_streaming, null);
            editAgentFromCommand('is_capable_vision false');
            assert.equal(requests.at(-1).fields.is_capable_vision, false);
            const count = requests.length;
            assert.equal(editAgentFromCommand('is_capable_vision maybe'), false);
            assert.equal(requests.length, count);
        `);
    }
});

test('MCP tool group metadata reaches the agent editor without relaying private MCP configuration', () => {
    const evaluate = surface('liteBridge');
    evaluate(`
        const tools = { mcp_one_list: { server: 'one', name: 'list' }, mcp_two_list: { server: 'two', name: 'list' } };
        const [agent] = webEvents({ type: 'response', action: 'get_agent', ok: true, mcp_tools: tools });
        assert.deepEqual(agent.mcp_tools, tools);
        const visibility = webEvents({ type: 'response', action: 'get_mcp_config', ok: true, config: 'private-config-fixture' });
        for (const action of ['get_mcp_config', 'save_mcp_config', 'query_mcp_tools', 'prepare_mcp_import', 'draft_mcp_import', 'apply_mcp_import']) {
            assert.equal(requestForWebView({ action, config: 'candidate' }), null);
            assert.deepEqual(webEvents({ type: 'response', action, ok: true, candidate: 'private-config-fixture', config: 'private-config-fixture' }), []);
        }
        assert.equal(JSON.stringify(visibility).includes('private-config-fixture'), false);
    `);
});

test('starter identities use unique colors and skip existing agents case-insensitively', () => {
    const cases = ['en', 'bn', 'hi'];
    const source = read('App.js');
    const start = source.indexOf('function showOnboardingModal()');
    const formCode = source.slice(start, source.indexOf("document.addEventListener('DOMContentLoaded'", start));
    for (const language of cases) {
        const run = surface('onboardingPersonas');
        run(`setUILanguage('${language}')`);
        run(run('onboardingPersonaCode()'));
        run(`
            const picks = Array.from({ length: 10 }, (_, index) => pickOnboardingPersona([], () => (index + 0.5) / 10));
            assert.deepEqual(picks.map(item => item.name), ['Rita', 'Maya', 'Nora', 'Leila', 'Sofia', 'Leo', 'Omar', 'Theo', 'Ravi', 'Mateo']);
            assert.equal(new Set(picks.map(item => item.color)).size, 10);
            assert.equal(picks.filter(item => item.pronouns === 'she/her').length, 5);
            assert.equal(picks.filter(item => item.pronouns === 'he/him').length, 5);
            assert.equal(new Set(picks.map(item => item.backstory)).size, 10);
            assert.equal(picks[0].backstory, catalog['${language}'].mobile_onboard_persona_rita);
            assert.equal(pickOnboardingPersona([{ name: 'rItA' }], () => 0).name, 'Maya');
            assert.equal(pickOnboardingPersona(picks, () => 0).name, '');
            const cachedAgents = [];
            function syncRGBPicker() {}
        `);
        run(formCode
            .replace(/\$\{scriptText\((['"])([^'"]+)\1\)\}/g, (_, quote, key) => JSON.stringify(catalog[language][key]))
            .replace(/\$\{htmlText\("([^"]+)"\)\}/g, (_, key) => catalog[language][key]));
        run(`
            Math.random = () => 0;
            showOnboardingModal();
            assert.equal(document.getElementById('onboard-name').value, 'Rita');
            assert.equal(document.getElementById('onboard-color').value, '#BD93F9');
            assert.equal(document.getElementById('onboard-pronouns').value, 'she/her');
            assert.equal(document.getElementById('onboard-backstory').value, catalog['${language}'].mobile_onboard_persona_rita);
            assert.equal(pickOnboardingPersona([{name:'Renamed', onboarding_persona:'Rita'}], () => 0).name,'Maya');
            document.getElementById('onboard-next-preset').onclick();
            assert.equal(document.getElementById('onboard-name').value, 'Maya');
            assert.equal(document.getElementById('onboard-backstory').value, catalog['${language}'].mobile_onboard_persona_maya);
            document.getElementById('onboard-name').value = 'Edited name';
            showOnboardingModal();
            assert.equal(document.getElementById('onboard-name').value, 'Edited name');
        `);
    }
});

test('device keyring requires a screen lock and uses Android authentication before touching the secret', async () => {
    const evaluate = surface('deviceKeyring', 'liteBridge');
    evaluate(`
        let secure = false, result = 'success', requirePIN = false, stalls = false;
        const calls = [];
        const native = {
            hasDeviceScreenLock: async () => secure,
            authenticateDevice: async (title, credentialLabel, pinOnly) => {
                calls.push(pinOnly ? 'pin' : 'authenticate');
                assert.equal(credentialLabel, 'Use screen lock');
                if (stalls) return new Promise(() => {});
                return result;
            },
            cancelDeviceAuthentication: async () => { calls.push('cancel'); },
        };
        const operation = async () => {
            calls.push('keystore');
            if (requirePIN && !calls.includes('pin')) {
                throw Object.assign(new Error(), { code: 'DEVICE_KEYRING_REAUTH' });
            }
            return 'fixture';
        };
    `);
    const authorize = "authorizeDeviceKeyring(native, 'Confirm', 'Use screen lock', operation)";
    assert.equal((await evaluate(authorize)).status, 'screen_lock_required');
    evaluate(`assert.deepEqual(calls, []); secure = true;`);
    assert.equal((await evaluate(authorize)).value, 'fixture');
    evaluate(`assert.deepEqual(calls.splice(0), ['authenticate', 'keystore']); result = 'cancelled';`);
    assert.equal((await evaluate(authorize)).status, 'cancelled');
    evaluate(`assert.deepEqual(calls.splice(0), ['authenticate']); stalls = true;`);
    const stuck = evaluate("authenticateDevice(native, 'Confirm', 'Use screen lock')");
    evaluate(`for (const callback of timers.values()) callback();`);
    assert.equal(await stuck, 'timed_out');
    evaluate(`assert.deepEqual(calls.splice(0), ['authenticate', 'cancel']); stalls = false; result = 'success'; requirePIN = true;`);
    assert.equal((await evaluate(authorize)).value, 'fixture');
    evaluate(`
        assert.deepEqual(calls, ['authenticate', 'keystore', 'pin', 'keystore']);
        assert.equal(requestForWebView({ action: 'set_mode', mode: 'EXECUTE', operation: 'device_authorized' }), null);
        assert.deepEqual(requestForWebView({ action: 'set_mode', mode: 'INTERMEDIATE' }),
            { action: 'set_mode', mode: 'INTERMEDIATE' });
        assert.equal(requestForWebView({ action: 'keyring_initialize' }), null);
        assert.equal(requestForWebView({ action: 'keyring_unlock', operation: 'resume' }), null);
        assert.deepEqual(webEvents({ type: 'response', action: 'keyring_generate', ok: true, password: 'fixture' }), []);
        const messages = webEvents({ type: 'response', action: 'keyring_unlock', ok: true, resumed_chat: true,
            status: { agents: [], session_id: 'saved', mode: 'PLAN' },
            messages: [{ role: 'agent', content: 'previous reply' }] });
        assert.equal(messages[0].type, 'clear_chat');
        assert.equal(messages[2].silent, true);
        assert.equal(messages[2].content, 'previous reply');
        for (const language of ['en', 'bn', 'hi']) {
            for (const key of ['get_started', 'welcome_back', 'resume', 'setup', 'unlock']) {
                assert.ok(catalog[language]['mobile_device_keyring_' + key]);
            }
        }
    `);
    const app = read('App.js');
    assert.match(app, /setUILanguage\(message.ui_language\)[\s\S]*?setIsInitializing\(false\)/);
    assert.match(app, /onPress=\{\(\) => startDeviceUnlock\(true\)\}/);
});


test('paragraph speech requests the next clip while native audio is still playing', () => {
    const runtime = vm.createContext({
        assert, AppState: { currentState: 'active', addEventListener: () => ({ remove() {} }) },
        uiText: key => key,
        useCallback: fn => fn,
        useEffect: fn => fn(),
        useState: initial => [initial, () => {}],
        useRef: current => ({ current }),
    });
    const controller = read('voice.js').split('export function VoicePanel')[0]
        .replace(/^import .*;\n/gm, '').replace(/^export /gm, '');
    vm.runInContext(controller, runtime);
    vm.runInContext(`
        const events = [];
        const native = {
            stopVoiceAudio: async () => {},
            playVoiceAudio: path => {
                events.push(path);
                return new Promise(() => {});
            },
        };
        const sent = [];
        const voice = useVoice(native, async (data, _, id) => {
            sent.push({ ...data, id });
            if (data.action === 'voice_speak') events.push(data.text);
        }, () => {});
        voice.receive({ status: { team: '/team', session_id: 'chat' } });
        voice.receive({ type: 'response', action: 'voice_get', ok: true, team: '/team',
            speech: { Rita: { provider: 'voxfederaide', sentences: true, auto: true } } });
        voice.setEnabled(true);
        voice.queueParagraphs('Rita', ['First. Still first.']);
        const first = sent.at(-1);
        assert.equal(first.operation, 'paragraph');
        assert.equal(first.text, 'First. Still first.');
        voice.queueParagraphs('Rita', ['Second']);
        assert.equal(sent.at(-1), first);
        voice.receive({ type: 'response', action: first.action, id: first.id, ok: true, audio_paths: ['/first.wav'] });
        assert.deepEqual(events, ['First. Still first.', '/first.wav', 'Second']);
        const second = sent.at(-1);
        voice.speak('Rita', 'First. Still first.\\nSecond', true);
        assert.equal(sent.at(-1), second, 'the final event must not replay paragraphs');
        voice.receive({ type: 'response', action: second.action, id: second.id, ok: true, audio_paths: ['/second.wav'] });
        voice.speak('Rita', 'Manual\\nPlayback');
        const manual = sent.at(-1);
        assert.equal(manual.operation, 'prepare_paragraphs');
        voice.receive({ type: 'response', action: manual.action, id: manual.id, ok: true, paragraphs: ['Manual', 'Playback'] });
        assert.equal(sent.at(-1).operation, 'manual_paragraph');
        assert.equal(sent.at(-1).text, 'Manual');
    `, runtime);
});

test('skills show active and passive groups and managed secrets stay off the WebView bridge', () => {
    const evaluate = surface('liteCommands', 'liteBridge');
    evaluate('const setAppearanceTheme = () => {};');
    evaluate(evaluate('liteCommands()'));
    evaluate('const run = (name, arg = "") => slashCommands.find(([names]) => names.includes(name))[2](arg);');
    evaluate("run('/secrets'); assert.deepEqual(notifications, [{type: '_managed_secrets_open'}]);");
    evaluate("assert.equal(run('/secrets', 'unexpected-value'), false);");
    evaluate("run('/skills'); assert.deepEqual(requests, [{action: 'get_skills'}]);");
    evaluate([
        "const names = ['managed_secrets_list', 'managed_secrets_save', 'managed_secrets_delete', 'managed_secrets_purge'];",
        "for (const action of names) {",
        "  assert.equal(requestForWebView({ action, secret: 'private' }), null);",
        "  assert.deepEqual(webEvents({ type: 'response', action, ok: true, names: ['token'], secret: 'private' }), []);",
        "}",
        "assert.equal(requestForWebView({action: 'input', text: 'hello', secret: 'private'}).secret, undefined);",
        "const [skills] = webEvents({type: 'response', action: 'get_skills', agent: 'Rita', ok: true, skills: ['playbook'], active_skills: ['action']});",
        "assert.equal(skills.content, 'Active skills\\naction\\n\\nPassive playbooks\\nplaybook');",
        "const [agent] = webEvents({type: 'response', action: 'get_agent', ok: true, active_skills: ['action']});",
        "assert.deepEqual(agent.active_skills, ['action']);",
    ].join('\n'));
});

test('the shared automation UI tests a guest contractor and protects schedule writes', () => {
    const evaluate = surface('automationView', 'liteBridge');
    evaluate(`
        document.addEventListener = () => {};
        const cachedAgents = [{ name: 'Rita' }];
        const activeInteraction = null;
        function toggleDrawer() {}
    `);
    evaluate(evaluate('automationView()'));
    evaluate(`
        openContractors('add');
        const list = requests.at(-1);
        assert.equal(list.action, 'contractors_list');
        receiveAutomation({ type: 'automation_reply', ok: true, action: list.action, value: list.value,
            installed: ['codex'], presets: [{ format: 'codex-app-server', executable: 'codex', arguments: ['app-server'] }] });
        const body = document.getElementById('automation-body');
        const actions = document.getElementById('automation-actions');
        const footerButton = label => actions.children.find(node => node.textContent === label);
        body.children.find(node => node.textContent === automationText.name).children[0].value = 'codex';
        assert.ok(!body.children.some(node => node.textContent === automationText.test_save));
        footerButton(automationText.test_save).onclick();
        const probe = requests.at(-1);
        assert.equal(probe.action, 'contractor_test');
        assert.equal(probe.settings.executable, 'codex');
        assert.deepEqual(probe.settings.arguments, ['app-server']);
        receiveAutomation({ type: 'automation_reply', ok: true, action: probe.action, value: probe.value, proof: 'tested' });
        assert.equal(requests.at(-1).action, 'contractor_save');
        assert.equal(requests.at(-1).call_id, 'tested');
        openContractors('add');
        const directList = requests.at(-1);
        receiveAutomation({ type: 'automation_reply', ok: true, action: directList.action, value: directList.value,
            presets: [{ format: 'text', executable: 'direct-cli', arguments: ['{prompt}'] }] });
        const format = body.children.find(node => node.textContent === automationText.format).children[0];
        format.value = 'text';
        format.onchange();
        body.children.find(node => node.textContent === automationText.name).children[0].value = 'direct';
        const replyFields = body.children.find(node => node.children.some(child => child.textContent === automationText.approval_reply));
        assert.equal(replyFields.hidden, false);
        replyFields.children[0].children[0].value = 'yes';
        footerButton(automationText.test_save).onclick();
        const direct = requests.at(-1).settings;
        assert.equal(direct.approval_reply, 'yes');
        assert.equal(direct.denial_reply, undefined);
        assert.equal(requestForWebView({ action: 'save_schedule', secret: 'keystore-password' }), null);
        assert.equal(requestForWebView({ action: 'delete_schedule', secret: 'keystore-password' }), null);
        openSchedulesModal();
        const listJobs = requests.at(-1);
        receiveAutomation({ type: 'automation_reply', action: listJobs.action, ok: true, value: listJobs.value,
            tasks: [], team: '/team', workspace: '/workspace', date: '2099-01-01', time: '10:00' });
        footerButton(automationText.add_schedule).onclick();
        const tools = requests.at(-1);
        receiveAutomation({ type: 'automation_reply', action: 'schedule_tools', value: tools.value, agent: 'Rita', ok: true,
            tools: [{ ID: 'search_web', Label: 'Search' }, { ID: 'save_file', Label: 'Write' }] });
        assert.equal(document.getElementById('automation-close').textContent, automationText.back);
        assert.equal(body.children[0].textContent, uiText('mobile_task_prompt'));
        assert.ok(!body.children.some(node => node.textContent === uiText('mobile_ide_save')));
        footerButton(uiText('mobile_ide_save')).onclick();
        assert.equal(document.getElementById('automation-feedback').textContent, uiText('mobile_automation_prompt_required'));
        body.children[0].children[0].value = 'Look up the forecast';
        footerButton(uiText('mobile_ide_save')).onclick();
        const review = notifications.at(-1);
        assert.equal(review.type, '_schedule_authorize');
        assert.deepEqual(review.settings.tools, ['search_web']);
        assert.equal(review.settings.repeat, 'once');
        assert.equal(review.secret, undefined);
        assert.equal(scheduleAuthorization(review).request.settings.prompt, 'Look up the forecast');
    `);
});

test('contractors can be deleted directly from the shared list with an in-app confirmation', () => {
    const evaluate = surface('automationView', 'liteBridge');
    evaluate(`
        document.addEventListener = () => {};
        const activeInteraction = null;
        function toggleDrawer() {}
    `);
    evaluate(evaluate('automationView()'));
    evaluate(`
        const body = document.getElementById('automation-body');
        function receiveList() {
            const list = requests.at(-1);
            assert.equal(list.action, 'contractors_list');
            receiveAutomation({ type: 'automation_reply', ok: true, action: list.action, value: list.value,
                profiles: [{ profile: { name: 'codex', executable: 'codex' }, revision: 'revision-1' }] });
        }
        function clickDelete() {
            const row = body.children.find(node => node.className === 'contractor-profile-actions');
            assert.equal(row.children[1].attributes['aria-label'], 'Delete contractor codex');
            row.children[1].onclick();
            assert.equal(body.children[0].textContent, 'Delete contractor codex?');
            return [document.getElementById('automation-close'), document.getElementById('automation-actions').children[0]];
        }
        openContractors();
        receiveList();
        const [cancel] = clickDelete();
        assert.equal(requests.at(-1).action, 'contractors_list');
        cancel.onclick();
        receiveList();
        const [, confirmDelete] = clickDelete();
        confirmDelete.onclick();
        const deletion = requests.at(-1);
        assert.equal(deletion.action, 'contractor_remove');
        assert.equal(deletion.name, 'codex');
        assert.equal(deletion.revision, 'revision-1');
        assert.equal(confirmDelete.disabled, true);
        receiveAutomation({ type: 'automation_reply', ok: false, action: deletion.action, value: deletion.value, error: 'Could not delete' });
        assert.equal(document.getElementById('automation-feedback').textContent, 'Could not delete');
        assert.equal(confirmDelete.disabled, false);
        confirmDelete.onclick();
        const retry = requests.at(-1);
        receiveAutomation({ type: 'automation_reply', ok: true, action: retry.action, value: retry.value });
        assert.equal(requests.at(-1).action, 'contractors_list');
        assert.equal(notifications.at(-1), 'Contractor deleted.');

        openContractors('delete codex');
        receiveList();
        assert.equal(body.children[0].textContent, 'Delete contractor codex?');
        assert.equal(requests.at(-1).action, 'contractors_list');
        document.getElementById('automation-close').onclick();
        openContractors('delete');
        receiveList();
        assert.equal(document.getElementById('automation-title').textContent, automationText.delete_contractor);
        body.children[0].onclick();
        assert.equal(body.children[0].textContent, 'Delete contractor codex?');
        assert.equal(requests.at(-1).action, 'contractors_list');
    `);
});

test('background chats switch on the main surface while preserving foreground and per-session drafts', () => {
    const evaluate = surface('automationView', 'liteBridge');
    evaluate(`
        let activeInteraction = null;
        const approval = [];
        document.addEventListener = () => {};
        chatInput.value = 'unsent foreground draft';
        chatContainer.scrollTop = 40;
        function isChatFollowing() { return false; }
        function toggleDrawer() {}
        function showToolModal(message) { approval.push(message); }
        function toolDisplayName(name) { return name; }
        function createChatBubble(role, sender, color, parent) {
            const block = parent.appendChild(document.createElement('article'));
            block.role = role;
            return block.appendChild(document.createElement('div')).appendChild(document.createElement('div'));
        }
        function renderBubbleContent(body, content) { body.textContent = content; }
        function makeToolRow(item, parent) {
            const row = parent.appendChild(document.createElement('section'));
            row.name = item.tool_name;
            return { row };
        }
        function finishSearchRow(entry, failed) { entry.row.textContent = failed ? 'failed' : 'successful'; }
        function flushBackgroundRequest() {
            const id = backgroundTimer;
            if (id) {
                const callback = timers.get(id);
                timers.delete(id);
                callback();
            }
            return requests.at(-1);
        }
        chatContainer.style.getPropertyValue = () => '';
    `);
    evaluate(evaluate('automationView()'));
    evaluate(`
        const running = { id: 'scheduled', title: 'Scheduled report', agent: 'Rita', state: 'waiting' };
        const dispatch = { id: 'dispatched', title: 'Team dispatch', agent: 'Mateo', state: 'running' };
        const first = { ...running, prompt: 'Generate a report', items: [
            { seq: 1, type: 'ai_delta', content: 'Ready', agent: 'Rita' },
            { seq: 2, type: 'tool_call', tool_name: 'search_web', agent: 'Rita' },
            { seq: 3, type: 'tool_result', tool_name: 'search_web', agent: 'Rita', summary: 'private result' },
        ], pending: [{ type:'clarification', call_id: 'question', agent: 'Rita', question: 'Which year?' }] };
        function reply(req, sessions, team = '/team') {
            receiveAutomation({ action: 'background_sessions', value: req.value, ok: true, team, sessions });
        }
        updateAutomationScope('/team', 'foreground');
        reply(flushBackgroundRequest(), [dispatch, running]);
        assert.equal(backgroundBadge.textContent, 2);
        assert.equal(backgroundBadge.dataset.waiting, 'true');
        backgroundBadge.onclick();
        assert.equal(backgroundChat.hidden, false);
        const loading = flushBackgroundRequest();
        assert.equal(loading.session_id, running.id);
        reply(loading, [dispatch, first]);
        assert.equal(backgroundTranscript.children[0].role, 'user');
        const replyBubble = backgroundTranscript.children[1];
        assert.equal(replyBubble.children[0].children[0].textContent, 'Ready');
        assert.equal(backgroundTranscript.children[2].textContent, 'successful');
        assert.equal(backgroundComposer.hidden, true);
        document.getElementById('background-pending').children[0].children[0].onclick();
        assert.equal(approval[0].call_id, 'question');
        assert.equal(approval[0].background, true);
        backgroundTranscript.scrollHeight = 1300;
        backgroundTranscript.clientHeight = 350;
        backgroundTranscript.scrollTop = 100;
        receiveAutomation({ type: 'background_changed', team: '/team' });
        const stream = flushBackgroundRequest();
        receiveAutomation({ type: 'background_changed', team: '/team' });
        assert.equal(flushBackgroundRequest(), stream, 'updates can wait behind one in-flight snapshot');
        const live = { ...first, items: [{ ...first.items[0], content: 'Updated live' }, ...first.items.slice(1)] };
        reply(stream, [dispatch, live]);
        assert.equal(replyBubble.children[0].children[0].textContent, 'Updated live');
        assert.equal(backgroundTranscript.scrollTop, 100);
        assert.equal(backgroundLatest.hidden, false);
        backgroundLatest.onclick();
        assert.equal(backgroundTranscript.scrollTop, 1300);
        assert.equal(backgroundLatest.hidden, true);
        const trailing = flushBackgroundRequest();
        assert.notEqual(trailing.value, stream.value);
        const terminal = { type: 'terminal_input', call_id: 'terminal', command: 'test prompt', prompt: 'Continue?', secret: true };
        reply(trailing, [dispatch, { ...live, pending: [terminal] }]);
        const terminalForm = document.getElementById('background-pending').children[0];
        const terminalInput = terminalForm.children[2].children[0];
        assert.equal(terminalInput.type, 'password');
        terminalInput.value = 'yes';
        terminalForm.onsubmit({ preventDefault() {} });
        assert.equal(requests.at(-1).call_id, 'terminal');
        assert.equal(requests.at(-1).response, 'yes');
        backgroundToggle.onclick();
        backgroundInput.value = 'background draft';
        backgroundSelection.value = dispatch.id;
        backgroundSelection.onchange();
        const other = flushBackgroundRequest();
        assert.equal(other.session_id, dispatch.id);
        reply(loading, [first]);
        assert.equal(backgroundSelected, dispatch.id);
        reply(other, [running, { ...dispatch, items: [], pending: [] }]);
        assert.equal(backgroundComposer.hidden, true);
        backgroundSelection.value = running.id;
        backgroundSelection.onchange();
        reply(flushBackgroundRequest(), [dispatch, first]);
        backgroundToggle.onclick();
        assert.equal(backgroundInput.value, 'background draft');
        backgroundSend.onclick();
        assert.equal(requests.at(-1).session_id, running.id);
        assert.equal(requests.at(-1).text, 'background draft');
        receiveAutomation({ action: 'background_send', value: running.id, ok: false, error: 'retry' });
        assert.equal(backgroundInput.value, 'background draft');
        backgroundSend.onclick();
        receiveAutomation({ action: 'background_send', value: running.id, ok: true });
        assert.equal(backgroundInput.value, '');
        document.getElementById('background-main').onclick();
        assert.equal(backgroundChat.hidden, true);
        assert.equal(chatInput.value, 'unsent foreground draft');
        assert.equal(chatContainer.scrollTop, 40);
        assert.ok(!requests.some(request => ['get_current_chat', 'load_session', 'new_session'].includes(request.action)));
    `);
});

test('the document touch guard allows scroll gestures in the background transcript and input area', () => {
    const app = read('App.js');
    const start = app.indexOf("document.addEventListener('touchmove', (e) =>");
    const end = app.indexOf('}, { passive: false });', start) + '}, { passive: false });'.length;
    assert.ok(start >= 0 && end > start);
    let touchMove;
    vm.runInNewContext(app.slice(start, end), { document: {
        addEventListener: (event, listener, options) => {
            assert.equal(event, 'touchmove');
            assert.equal(options.passive, false);
            touchMove = listener;
        },
    } });
    for (const id of ['#background-transcript', '#background-pending', '#background-interject', '#chat-container', null]) {
        let blocked = false;
        touchMove({
            target: { closest: selector => id && selector.split(', ').includes(id) },
            preventDefault() { blocked = true; },
        });
        assert.equal(blocked, id === null);
    }
});

test('schedule review submits only after biometrics or an explicitly entered master password', async () => {
    const evaluate = surface('liteBridge');
    const app = read('App.js');
    const submit = app.slice(app.indexOf('  const submitScheduleReview ='), app.indexOf('  const nextSecretRequest ='));
    evaluate(`
        const active = { team: '/team', session: 'foreground' };
        const currentModeScope = { current: active }, passwordRef = { current: 'unlocked-master' };
        const scheduleReview = { current: null }, requestSequence = { current: 0 };
        let fallback = false, biometric, supplied = 0;
        const setScheduleBusy = () => {}, setSchedulePassword = () => {}, setScheduleError = () => {};
        const setScheduleFallback = value => { fallback = value; };
        function closeScheduleReview() { scheduleReview.current = null; }
        function openReview() {
            scheduleReview.current = { authorization: { request: { action: 'save_schedule', path: '/team' } }, scope: active };
        }
        const LocalAuthentication = {
            authenticateAsync(options) {
                assert.equal(options.disableDeviceFallback, true);
                assert.equal(options.biometricsSecurityLevel, 'strong');
                supplied++;
                return new Promise(resolve => { biometric = resolve; });
            },
        };
        const sendRequest = async (request, password, id) => requests.push({ request, password, id });
        openReview();
    `);
    evaluate(submit);
    let authorization = evaluate('submitScheduleReview()');
    evaluate(`assert.equal(requests.length, 0); biometric({ success: false });`);
    await authorization;
    evaluate(`assert.equal(fallback, true); assert.equal(requests.length, 0);`);
    await evaluate("submitScheduleReview('typed-master')");
    evaluate(`
        assert.equal(requests[0].request.secret, 'typed-master');
        assert.equal(requests[0].password, 'unlocked-master');
        assert.equal(supplied, 1);
        openReview();
    `);
    authorization = evaluate('submitScheduleReview()');
    evaluate(`biometric({ success: true });`);
    await authorization;
    evaluate(`assert.equal(requests[1].request.secret, 'unlocked-master'); openReview();`);
    authorization = evaluate('submitScheduleReview()');
    evaluate(`currentModeScope.current = { ...active, session: 'different-chat' }; biometric({ success: true });`);
    await authorization;
    evaluate(`assert.equal(requests.length, 2); assert.equal(scheduleReview.current, null);`);
});

test('research progress is localized, scoped to the active tool and measured in evidence tokens', () => {
    for (const locale of ['en','bn','hi']) {
        const evaluate = surface('chatActivity', 'chatMedia', 'liteBridge');
        evaluate(`setUILanguage('${locale}')`);
        const script = evaluate('chatActivity()');
        evaluate(script.slice(script.indexOf('function beginToolRow'), script.indexOf('function showTerminalOutput')));
        evaluate(evaluate('chatMediaView()'));
        evaluate(`
            const pendingToolRows = new Map(), isChatFollowing = () => false;
            const isTerminalTool = () => false, markToolRunning = () => {}, renderEditPreview = () => {};
            const makeToolRow = () => ({row:new Element(), output:new Element(), diff:{hasChildNodes:()=>false}});
            const toolDisplayName = name => name;
            const tool_name = 'perform_research', agent = 'Rita';
            beginToolRow({agent,tool_name,arguments:{topic:'Test'}});
            const key = JSON.stringify([agent,tool_name]);
            const entry = pendingToolRows.get(key)[0];
            const a = {agent,worker_progress_id:'91',worker:'A',phase:'queued',research_task:'A <script>',evidence_target:10000,evidence_tokens:0};
            updateSubagentProgress(a);
            updateSubagentProgress({...a,worker:'B',worker_progress_id:'92',phase:'complete',evidence_tokens:10000});
            updateSubagentProgress({...a,agent:'Other',phase:'failed'});
            updateSubagentProgress({...a,phase:'screening',evidence_tokens:6300,detail:'<img onerror=fail>'});
            const panel = entry.research;
            assert.equal(panel.workers.size,2);
            assert.ok(panel.heading.textContent.includes('1/2'));
            const worker = panel.workers.get('91');
            assert.equal(worker.phase.textContent,uiText('mobile_research_screening'));
            assert.equal(worker.bar.max,10000);
            assert.equal(worker.bar.value,6300);
            assert.ok(worker.budget.textContent.includes('63%'));
            assert.equal(worker.detail.textContent,'<img onerror=fail>');
            assert.equal(worker.detail.children.length,0);
            updateSubagentProgress({...a,phase:'retrying'});
            assert.equal(worker.phase.textContent,uiText('mobile_research_retry'));
            updateSubagentProgress({agent,worker:'Report',phase:'reporting'});
            assert.equal(panel.synthesis.textContent,uiText('mobile_research_synthesis'));
            pendingToolRows.clear();
            updateSubagentProgress({...a,phase:'complete'});
            assert.equal(worker.phase.textContent,uiText('mobile_research_retry'));
            const path = 'research/Study_20261223_102312.123456789/Study';
            assert.equal(toolPDFPath(tool_name,path+'.md\\n'+path+'.pdf\\n\\n# Study'),path+'.pdf');
            assert.equal(toolPDFPath(tool_name,path+'.md\\n../private.pdf'),'');
            assert.equal(toolPDFPath(tool_name,'Error: no report\\n'+path+'.pdf'),'');
        `);
    }
});

test('/limits routes through the IDE bridge and restores unlimited values on open', () => {
    const evaluate = surface('ideCsv', 'ideFileIcons', 'ideGitView', 'ideView', 'liteCommands', 'liteBridge');
    evaluate(evaluate('ideView()'));
    evaluate('const setAppearanceTheme = () => {}; let result; function showCommandOutput(title, text) { result = text; }');
    evaluate(evaluate('liteCommands()'));
    evaluate(`
        slashCommands.find(([names]) => names.includes('/limits'))[2]('file 8MiB');
        const request = requestForWebView(requests.pop());
        assert.equal(request.action, 'ide_limits');
        assert.equal(request.text, 'file 8MiB');
        const limits = {file: 8388608, csv_rows: 0};
        receiveIDE(webEvents({type:'response', ...request, ok:true, limits, defaults:{file:1048576, csv_rows:10000}})[0]);
        assert.match(result, /file = 8192 KiB/);
        assert.match(result, /csv_rows = unlimited/);
        ideLimits = {};
        receiveIDE({action:'ide_open', ok:true, limits});
        assert.equal(ideLimit('csv_rows', 10000), Infinity);
    `);
});

test('large IDE saves wait for acknowledgements and preserve Unicode across parts', () => {
    const evaluate = surface('ideCsv', 'ideFileIcons', 'ideGitView', 'ideView');
    evaluate(evaluate('ideView()'));
    evaluate(`
        const original = 'x'.repeat(2 * 1024 * 1024 - 1) + '🦊more';
        let finished = false;
        sendIDEFile({ path: 'big.txt' }, original, msg => { finished = msg.ok; });
        const first = requests.pop();
        assert.equal(first.operation, 'more');
        assert.ok(first.text.endsWith('x'));
        assert.equal(finished, false);
        receiveIDE({ok:true, value:first.value});
        const last = requests.pop();
        assert.equal(last.session_id, first.session_id);
        assert.equal(last.page, 1);
        assert.equal(last.operation, 'finish');
        assert.equal(first.text + last.text, original);
        receiveIDE({ok:true, value:last.value});
        assert.ok(finished);
    `);
});

test('steering follows foreground status, preserves scope, and clears after delivery', () => {
    for (const language of ['en', 'bn', 'hi']) {
        const evaluate = surface('chatActivity', 'liteBridge');
        evaluate(`setUILanguage('${language}')`);
        const script = evaluate('chatActivity()');
        evaluate(script.slice(0, script.indexOf('function activityText')));
        evaluate(`
            const state = { team: '/A', session_id: 'chat', busy: true, pending_steering: 1 };
            renderTurnQueue(state);
            assert.equal(steeringNow.hidden, false);
            assert.equal(turnQueueLabel.textContent, uiText('mobile_steering_agent'));
            renderTurnQueue({ ...state, waiting_tool: true });
            assert.equal(turnQueueLabel.textContent, uiText('mobile_steering_tool'));
            steeringNow.onclick();
            assert.deepEqual(requestForWebView(requests.pop()), { action:'send_steering_now', session_id:'chat', path:'/A' });
            const [ack] = webEvents({ type:'response', action:'send_steering_now', ok:true,
                status:{ ...state, pending_steering:0 } });
            renderTurnQueue(ack);
            assert.ok(steeringNow.hidden && turnQueue.hidden);
            assert.equal(steeringNow.onclick, null);
        `);
    }
});

test('fresh chats rotate paired greetings and editable ideas in every language', () => {
    for (const language of ['en', 'bn', 'hi']) {
        const run = surface('freshChat');
        run("setUILanguage('" + language + "')");
        const markup = run('freshChatMarkup()');
        assert.equal(markup.match(/class="starter-card"/g).length, 4);
        assert.match(markup, /id="welcome-hero">\s*<h1 id="starter-title"><\/h1>\s*<p id="starter-subtitle"><\/p>/);
        assert.equal(markup.match(/<button /g).length, 4);
        assert.ok(markup.includes(catalog[language].mobile_starter_make_game));
        run(`
            Object.assign(chatInput, { value: '', focus() {}, dispatchEvent() {} });
            class Event {}
            function setPromptText(text) { chatInput.value = text; }
            const starter = id => document.getElementById('starter-' + id);
        `);
        run(run('freshChatScript()'));
        const titles = new Set();
        for (let i = 0; i < 10; i++) {
            const title = run("starter('title').textContent");
            titles.add(title);
            const key = Object.keys(catalog[language]).find(k => k.startsWith('mobile_starter_title_') && catalog[language][k] === title);
            assert.equal(run("starter('subtitle').textContent"), catalog[language][key.replace('title_', 'subtitle_')]);
            run('refreshFreshChat()');
        }
        assert.equal(titles.size, 10);
        for (const kind of ['research', 'game', 'programming', 'guide']) {
            const ideas = new Set();
            for (let i = 0; i < 10; i++) {
                const idea = run(`starter('${kind}-idea').textContent`);
                if (kind === 'programming') {
                    assert.match(idea, /Python|Go|Rust|C/);
                    assert.doesNotMatch(idea, /java|html|typescript/i);
                }
                ideas.add(idea);
                run(`starter('${kind}').onclick()`);
                assert.equal(run('chatInput.value'), catalog[language]['mobile_starter_' + kind + '_prompt'].replace('{idea}', idea));
                assert.equal(run(`starter('${kind}-idea').textContent`), idea);
                run('refreshFreshChat()');
            }
            assert.equal(ideas.size, 10);
            if (kind === 'guide') assert.match(run('chatInput.value'), /federaide.rocklab.in\/manual.html/);
            if (kind === 'research' || kind === 'game') assert.match(run('chatInput.value'), kind === 'game' ? /HTML.*JavaScript.*index\.html/ : /perform_research/);
        }
        run("chatInput.value = 'draft'; starter('game').onclick()");
        assert.match(run('chatInput.value'), /^draft\n\n/);
        assert.equal(run('requests.length'), 0);
    }
});

test('header, no-memory toggle and drawer restore the attached welcome screen', () => {
    const run = surface('freshChat');
    const app = read('App.js');
    const section = (start, end) => {
        const from = app.indexOf(start), to = app.indexOf(end, from);
        assert.ok(from >= 0 && to > from);
        return app.slice(from, to);
    };
    run(`
        const welcomeHero = document.getElementById('welcome-hero');
        chatContainer.appendChild(welcomeHero);
        // Like a browser, stop resolving descendants when their parent leaves the document.
        const lookup = document.getElementById;
        document.getElementById = id => id.startsWith('starter-') && !chatContainer.children.includes(welcomeHero)
            ? null : lookup(id);
        Object.defineProperty(chatContainer, 'innerHTML', { set() { this.replaceChildren(); } });
        let isChatEmpty = false, isNoMemorySession = false;
        const activeAgentMessages = new Map(), workingAgentsMap = new Map(), agentActivities = new Map(), workingIndicator = new Element();
        function updateNewChatButtonState() {}
        function clearLiteActivity() {}
        function stopReactorAnimation() {}
        function toggleDrawer() {}
        ${section('const btnHeaderNewChat =', 'function openMcpModal()')}
        ${section("document.getElementById('btn-tray-new-chat').onclick", "document.getElementById('btn-tray-inner-life').onclick")}
        function receive(msg) {
            switch (msg.type) {
                ${section('case "clear_chat":', 'case "confirm_tool":')}
            }
        }
    `);
    run(run('freshChatScript()'));
    run(`
        for (const [button, noMemory, withMessages] of [
            ['header', false, true], ['header', true, false], ['header', false, false], ['tray', false, true],
        ]) {
            if (withMessages) {
                isChatEmpty = false;
                welcomeHero.style.display = 'none';
                chatContainer.appendChild(new Element());
            }
            const fields = ['starter-title', 'starter-research-idea', 'starter-game-idea', 'starter-programming-idea', 'starter-guide-idea'];
            const before = fields.map(id => document.getElementById(id).textContent);
            document.getElementById('btn-' + button + '-new-chat').onclick();
            const request = requests.pop();
            assert.equal(request.action, 'clear_all');
            assert.equal(!!request.no_memory, noMemory);
            receive({ type: 'clear_chat', is_nomem: noMemory });
            assert.equal(chatContainer.children.length, 1);
            assert.equal(chatContainer.children[0], welcomeHero);
            assert.equal(welcomeHero.style.display, 'block');
            assert.equal(isChatEmpty, true);
            assert.equal(isNoMemorySession, noMemory);
            fields.forEach((id, i) => {
                const value = document.getElementById(id).textContent;
                assert.ok(value && value !== before[i]);
            });
        }
    `);
});

test('Teams opens the selected peer safely and returns after authorization or cancellation', () => {
    for (const lang of ['en', 'bn', 'hi']) {
        const evaluate = surface('automationView', 'liteBridge');
        evaluate(`
            setUILanguage(${JSON.stringify(lang)});
            document.addEventListener = () => {};
            const activeInteraction = null;
            const toolDisplayName = name => name;
            const closeAppearance = () => closeAutomation();
        `);
        evaluate(evaluate('automationView()'));
        evaluate(`
            const team = document.getElementById('teams-modal');
            const list = document.getElementById('team-peer-list');
            const edit = { path:'/active', peers:['One','Two'] };
            renderTeamPeers(edit, false);
            assert.equal(list.children[1].children.length, 1);
            renderTeamPeers(edit, true);
            const button = list.children[1].children[1];
            assert.equal(button.textContent, uiText('mobile_peer_permissions'));
            button.onclick();
            const old = requests.at(-1);
            assert.equal(old.name, 'Two');
            assert.equal(old.path, edit.path);
            assert.equal(old.action, 'dispatch_policy_get');
            automationBack.onclick();
            assert.equal(team.style.display, 'flex');
            button.onclick();
            const reply = {type:'automation_reply',ok:true,action:old.action,peer:'Two',
                team:edit.path,revision:'rev',tools:['read'],policy:{tools:['read'],state:{memory:true}}};
            receiveAutomation({...reply,value:old.value});
            assert.equal(automationPanel,'dispatch');
            receiveAutomation({...reply,value:requests.at(-1).value});
            assert.equal(automationPanel,'dispatch_edit');
            automationBody.children[2].children[0].checked = true;
            automationActions.children[0].onclick();
            const review = notifications.at(-1);
            assert.equal(review.type,'_schedule_authorize');
            const write = scheduleAuthorization(review).request;
            assert.equal(write.revision,'rev');
            assert.equal(write.name,'Two');
            assert.deepEqual(write.settings,{tools:['read'],state:{memory:true,affect:true}});
            receiveAutomation({type:'automation_reply',ok:true,action:write.action,value:write.value});
            assert.equal(team.style.display,'flex');
            assert.equal(automationPanel,'');
            confirmAgentDeletion('Rita');
            automationBack.onclick();
            assert.equal(requests.length,2);
            confirmAgentDeletion('Rita');
            automationActions.children[0].onclick();
            assert.deepEqual(requests.at(-1),{action:'delete_agent',name:'Rita'});
        `);
    }
});

test('standalone commands replace duplicate team, settings, agent and mode spellings', () => {
    const evaluate = surface('liteCommands');
    evaluate(`
        const cachedAgents = [{name:'Rita'}], activeAgentName = 'Rita', cachedTeams = [];
        const setAppearanceTheme = () => {};
        const globalSettingFields = {chat_alignment:'cfg-chat-alignment',chat_width_percent:'cfg-chat-width'};
        const openAgentConfig = (...args) => notifications.push(args);
        const confirmAgentDeletion = name => notifications.push(name);
    `);
    evaluate(evaluate('liteCommands()'));
    evaluate(`
        const run = (name, arg = '') => slashCommands.find(([names]) => names.includes(name))[2](arg);
        for (const arg of ['list','workspace']) assert.equal(run('/team',arg),false);
        for (const arg of ['chat_alignment both_left','chat_width_percent 70','languages en','fonts'])
            assert.equal(run('/settings',arg),false);
        for (const arg of ['safe','semi','full','plan','intermediate','execute','semi-auto','full-auto'])
            assert.equal(run('/mode',arg),false);
        assert.equal(run('/edit','subagent_context 2000'),false);
        assert.equal(requests.length,0);
        assert.equal(run('/yolo','extra'),false);
        assert.equal(run('/semi','extra'),false);
        run('/yolo');
        assert.deepEqual(notifications.at(-1),{type:'_request_full_auto_auth'});
        assert.equal(requests.length,0);
        run('/semi');
        assert.deepEqual(requests.at(-1),{action:'set_mode',mode:'INTERMEDIATE'});
        run('/safe');
        assert.deepEqual(requests.at(-1),{action:'set_mode',mode:'PLAN'});
        run('/team','workspace whitelist .go Makefile');
        assert.deepEqual(requests.at(-1),{action:'workspace_allowlist',text:'.go Makefile'});
        run('/tools','rita');
        assert.deepEqual(notifications.at(-1),['Rita','manage',true]);
        run('/delete_agent','rita');
        assert.equal(notifications.at(-1),'Rita');
    `);
});

test('live queue highlights individual turns and preserves position across reviews', () => {
    for (const lang of ['en', 'bn', 'hi']) {
        const run = surface('chatActivity', 'liteBridge');
        run("setUILanguage('" + lang + "')");
        const script = run('chatActivity()');
        run(script.slice(0, script.indexOf('function activityText')));
        run(`
            const stage = { executing:[true,false], parallel:true, path:['Ada'], names:['Cal','Dan'] };
            const review = { review:true, names:['Ada'] };
            const state = { session_id:'session', team:'team', busy:true, agents:[{name:'Cal',color:'#abcdef'},{name:'Ada',color:'#fedcba'}],
                queue_timeline:[{names:['Ada']},stage,review,{names:['Cal']}] };
            const [status] = webEvents({ type:'response', action:'get_turn_status', ok:true, status:state });
            renderTurnQueue({...state,queue_timeline:[{names:['Ada'],executing:[true]},{names:['Cal']}]});
            const row = turnQueueNext;
            const text = () => row.children.map(c=>c.textContent).join('');
            const colors = () => row.children.filter(c=>c.style.color).map(c=>c.style.color);
            assert.equal(turnQueue.hidden,false);
            assert.equal(text(),uiText('queued_agents')+' Ada → Cal');
            renderTurnQueue({...state,queue_timeline:[
                {names:['Ada']},{path:['Ada'],names:['Ben']},{path:['Ada','Ben'],names:['Cal']},
                {path:[],names:['Ada'],executing:[true]},{names:['Dan']}
            ]});
            assert.equal(text(),uiText('queued_agents')+' Ada → Ben → Cal → Ada → Dan');
            assert.deepEqual(colors(),['#fedcba']);
            assert.deepEqual(row.children.filter(c=>c.textContent==='Ada').map(c=>!!c.style.color),[false,true]);
            row.scrollLeft=4;
            renderTurnQueue(status);
            assert.equal(row.scrollLeft,4);
            assert.equal(text(),uiText('queued_agents')+' Ada → [Cal ∥ Dan] → Ada → Cal');
            assert.deepEqual(colors(),['#abcdef']);
            row.scrollLeft=18;
            renderTurnQueue(status);
            assert.equal(row.scrollLeft,18);
            renderTurnQueue({...state,queue_timeline:[{names:['Ada']},{...stage,executing:[false,false]},{...review,executing:[true]},{names:['Cal']}],pending_steering:1});
            assert.deepEqual(colors(),['#fedcba']);
            assert.equal(row.scrollLeft,18);
            assert.ok(!steeringNow.hidden);
            row.scrollWidth=125;
            row.clientWidth=105;
            window.matchMedia=()=>({matches:true});
            rollQueue();
            assert.equal(row.scrollLeft,18);
            window.matchMedia=()=>({matches:false});
            rollQueue();
            assert.equal(row.scrollLeft,19);
            rollQueue();
            rollQueue();
            assert.equal(row.scrollLeft,0);
            renderTurnQueue({...state,busy:false,paused:true});
            assert.deepEqual(colors(),[]);
            assert.ok(!turnQueueResume.hidden && !row.hidden);
            turnQueueResume.onclick();
            assert.equal(requests.at(-2).text,'@resume');
            renderTurnQueue({...state,queue_timeline:[{names:['Ada']},stage,{path:['Ada'],names:['Ada']}]});
            assert.equal(text(),uiText('queued_agents')+' Ada → [Cal ∥ Dan] → Ada');
            renderTurnQueue({...state,queue_timeline:[
                {parallel:true,names:['Ada','Ben']},stage,review,
                {path:['Ben'],names:['Eve']},{review:true,names:['Ben']},{names:['Cal']}
            ]});
            assert.equal(text(),uiText('queued_agents')+' [Ada → [Cal ∥ Dan] → Ada ∥ Ben → Eve → Ben] → Cal');
            assert.deepEqual(colors(),['#abcdef']);
            renderTurnQueue({session_id:'fresh'});
            assert.ok(turnQueue.hidden && turnQueueResume.hidden);
        `);
    }
});

test('registration receipts update only their own timestamp, including closed receipts', () => {
    const run = surface('chatActivity', 'liteBridge');
    const script = run('chatActivity()');
    run(script.slice(0, script.indexOf('function activityText')));
    run(`
        const first = new Element(), second = new Element();
        showDelivery(first, {delivery_id:'a'});
        showDelivery(second, {delivery_id:'b'});
        renderTurnQueue({team:'t',session_id:'s',pending_steering:2,waiting_agent:'Rita'});
        assert.ok(turnQueueLabel.textContent.includes('Rita'));
        finishDelivery({delivery_id:'b',registered_at:123456789});
        assert.equal(second.textContent,new Date(123456789).toTimeString().slice(0,5));
        assert.equal(first.className,'delivery pending');
        finishDelivery({delivery_id:'a'});
        assert.equal(first.textContent,uiText('mobile_steering_cancelled'));
        assert.equal(deliverySlots.size,0);
    `);
});

test('merge decisions require a choice and confirmation and cannot be sent twice', () => {
    for (const side of ['local','remote']) {
        const run = surface('liteBridge');
        const app = read('App.js');
        const start = app.indexOf('const mergeDialog =');
        const code = app.slice(start,app.indexOf("        });",app.indexOf("mergeDialog.addEventListener('keydown'",start))+11);
        run(run('`'+code+'`'));
        run(`
            mergeDialog.showModal = () => mergeDialog.open = true;
            displayMerge({name:'Test',path:'/team',call_id:'one',local:'a',remote:'b',branch:'main'});
            mergeButtons[3].onclick();
            const choice = document.getElementById('merge-${side}');
            choice.onclick();
            mergeDialog.dispatch('cancel',{preventDefault() {}});
            assert.ok(mergeDialog.open && !choice.hidden && !requests.length);
            choice.onclick();
            mergeButtons[3].onclick();
            mergeButtons[3].onclick();
            assert.equal(requests.length,1);
            assert.deepEqual(requestForWebView(requests[0]),{action:'team_operation',operation:'keep_${side}',path:'/team',call_id:'one',approved:true});
            const [reply,status] = webEvents({type:'response',action:'team_operation',decision_id:'one',ok:true,status:{team_git_conflict:null}});
            assert.equal(reply.type,'team_git_result');
            const [receipt] = webEvents({type:'response',action:'get_turn_status',decision_id:'one',ok:true});
            assert.equal(receipt.type,'team_git_result');
            assert.equal(receipt.decision_id,'one');
            assert.equal(status.team_git_conflict,null);
        `);
    }
});

test('moving the active team updates its path without clearing chat or restoring permissions', () => {
    const evaluate = surface('liteBridge');
    evaluate(`
        const status = {team:'/teams/darkstar', session_id:'same-chat', active_agent:'Leila'};
        const events = webEvents({type:'response', action:'save_team', ok:true, cleared:false, status,
            teams:[{name:'Darkstar',path:status.team,is_active:true}], editing_team:{name:'Darkstar',path:status.team}});
        assert.deepEqual(events.map(e=>e.type), ['status_bar','teams_data']);
        assert.equal(events[0].team,status.team);
        assert.equal(events[1].editing_team.name,'Darkstar');
        const notices = webEvents({type:'response',action:'get_status',ok:true,status:{...status,tool_policy_unavailable:'Leila, Rita'}});
        assert.equal(notices.at(-1).type,'notice');
        assert.match(notices.at(-1).content,/Leila, Rita/);
    `);
});

test('slash suggestions use acknowledged settings and the named agent in each language', () => {
    for (const lang of ['en', 'bn', 'hi']) {
        const evaluate = surface('liteCommands');
        evaluate(`
            setUILanguage('${lang}');
            const setAppearanceTheme = () => {}, savedAppearanceTheme = () => 'moon', appearanceTone = 'dark';
            const globalSettingFields = {interrupt_mode:'cfg-interrupt-mode', chat_width_percent:'cfg-chat-width'};
            const cachedTeams = [{name:'Example',is_active:true}], currentAgentMode='EXECUTE', activeAgentName='Ada';
            const cachedAgents = [
                {name:'Ada',model:'active',slash:{temperature:0,enable_streaming:null,use_backup:false}},
                {name:'Ben',model:'other',slash:{mood_duration:2.5,timeout:900,temperature:1,enable_streaming:true,use_backup:true}}
            ];
            Object.assign(document.getElementById('cfg-interrupt-mode'), {tagName:'SELECT',value:'steer',
                options:[{value:'steer',text:'steer'},{value:'immediate',text:'immediate'}]});
        `);
        evaluate(evaluate('liteCommands()'));
        evaluate(`
            const lookup = (text, name) => slashSuggestions(text).matches.find(item => item.match === name+' ');
            rememberSlashSettings({interrupt_mode:'immediate',chat_width_percent:80,embedding_api_key:'PRIVATE',attachment_max_lines:0,attachment_max_kb:2048,attachment_folder_max_kb:300});
            for (const [key,n] of Object.entries({attachment_max_lines:0,attachment_max_kb:2048,attachment_folder_max_kb:300})) {
                assert.equal(lookup('/settings '+key+' ',String(n)).current,true);
                applySlashSetting(key+' '+n);
                assert.deepEqual(requests.at(-1).settings,{[key]:n});
                assert.equal(applySlashSetting(key+' -1'),false);
            }
            assert.equal(applySlashSetting('attachment_max_kb 0'),false);
            assert.ok(lookup('/settings ', 'interrupt_mode').desc.includes(catalog['${lang}'].current_s.replace('%s','immediate')));
            assert.equal(lookup('/settings interrupt_mode ', 'immediate').current,true);
            assert.equal(lookup('/settings interrupt_mode ', 'steer').current,false);
            assert.equal(lookup('/width ', '80').current,true);
            assert.equal(lookup('/', '/yolo').current,true);
            assert.equal(lookup('/team switch ', 'Example').current,true);
            assert.equal(lookup('/edit ', 'temperature').desc.includes('0'),true);
            assert.equal(lookup('/edit enable_streaming ', 'default').current,true);
            assert.equal(lookup('/edit Ben enable_streaming ', 'yes').current,true);
            assert.ok(lookup('/edit Ben ', 'timeout').desc.includes('900'));
            document.getElementById('cfg-agent-timeout').cloneNode = () => ({
                type:'number', valueAsNumber:1200, checkValidity:()=>true
            });
            assert.ok(lookup('/edit Ben ', 'mood_duration').desc.includes('2.5×'));
            assert.equal(lookup('/edit Ben mood_duration ', '2.5').current,true);
            for (const key of ['acute_duration', 'mood_duration', 'relational_acute_duration', 'relational_mood_duration', 'drive_duration']) {
                editAgentFromCommand('Ben '+key+' 0.01');
                assert.deepEqual(requests.at(-1).fields,{name:'Ben',[key]:0.01});
                editAgentFromCommand(key+' 100');
                assert.deepEqual(requests.at(-1).fields,{name:'Ada',[key]:100});
                for (const bad of ['NaN','0','100.01','-1']) assert.equal(editAgentFromCommand(key+' '+bad),false);
            }
            editAgentFromCommand('Ben timeout 1200');
            assert.deepEqual(requests.at(-1).fields,{name:'Ben',timeout_seconds:1200});
            assert.equal(lookup('/edit use_backup ', 'no').current,true);
            assert.equal(lookup('/edit Ben use_backup ', 'yes').current,true);
            document.getElementById('cfg-agent-backstory').value='PRIVATE';
            assert.equal(slashSuggestions('/edit Ben backstory ').matches.length,0);
            assert.ok(!JSON.stringify(slashGlobals).includes('PRIVATE'));
            rememberSlashSettings({interrupt_mode:'steer'});
            assert.equal(lookup('/settings interrupt_mode ', 'steer').current,true);
        `);
    }
});

test('IDE title parks folders, dirty tabs, run and settings views until drawer resume', () => {
    const run = surface('ideCsv', 'ideFileIcons', 'ideGitView', 'ideView');
    run(run('ideView()'));
    run(`
        const closeAppearance = () => {}, toggleDrawer = () => {};
        const title = document.getElementById('ide-title');
        ideWorkspace = '/workspace';
        ideRoot.hidden = true;
        ideTabs.querySelector = () => null;
        const state = {path:'nested', items:[], marked:new Set(['nested/file.txt']), expanded:new Set()};
        ideDirectory.set(ideWorkspace, state);
        document.getElementById('ide-filter').value = 'file';
        document.getElementById('ide-file-list').scrollTop = 80;
        showIDEPanel(ideBrowser);
        title.onclick();
        assert.equal(ideRoot.hidden, true);
        assert.equal(notifications.at(-1).visible, false);
        resumeMobileIDE();
        assert.equal(ideBrowser.hidden, false);
        assert.equal(notifications.at(-1).visible, true);
        assert.equal(document.getElementById('ide-filter').value, 'file');
        assert.equal(document.getElementById('ide-file-list').scrollTop, 80);
        assert.equal(state.marked.size, 1);
        const file = {workspace:ideWorkspace, kind:'file', path:'nested/file.txt', dirty:true,
            node:new Element(), editor:{value:'pending',selectionStart:2}};
        ideFiles.set('file',file);
        const run = {workspace:ideWorkspace, kind:'run', path:'job', running:true, node:new Element()};
        ideExecutions.set('run',run);
        for (const tab of [file,run]) {
            activateIDETab(tab);
            title.onclick();
            resumeMobileIDE();
            assert.equal(ideActive,tab);
            assert.equal((tab===file ? ideBuffers : ideRuns).hidden,false);
        }
        showIDEPanel(ideSettingsForm);
        title.onclick();
        resumeMobileIDE();
        assert.equal(ideSettingsForm.hidden,false);
        assert.equal(file.editor.value,'pending');
        assert.equal(file.editor.selectionStart,2);
        assert.equal(file.dirty,true);
        assert.equal(run.running,true);
        assert.equal(requests.length,0);
        title.onclick();
        updateIDEWorkspace('/other');
        resumeMobileIDE();
        assert.equal(ideActive,null);
        assert.equal(requests.at(-1).workspace,'/other');
        title.onclick();
        receiveIDE({value:requests.at(-1).value,ok:true,workspace:'/other',directory:true,path:'.',items:[]});
        assert.equal(ideRoot.hidden,true);
        resumeMobileIDE();
        assert.equal(ideDirectory.get('/other').path,'.');
    `);
    assert.match(read('App.js'), /getElementById\('btn-tray-directory'\).onclick = resumeMobileIDE/);
});

test('live reasoning stays separate for concurrent agents, answers and tools', () => {
    const run = surface('chatActivity', 'liteBridge');
    const source = run('chatActivity()');
    run(source.slice(source.indexOf('const activeThinking'), source.indexOf('const responseTurns')));
    run(`
        const isChatFollowing = () => false;
        Element.prototype.append = function(text) {this.textContent += text};
        const thought = (agent, content) => appendThinking(webEvents({type:'thought',agent,content})[0]);
        thought('Ada','<img>');
        thought('Ben','second');
        thought('Ada',' first');
        const [a,b] = chatContainer.children;
        assert.ok(!a.open && !b.open);
        assert.equal(a.children[1].textContent,'<img> first');
        assert.equal(b.children[1].textContent,'second');
        toggleThinking();
        assert.ok(a.open && b.open);
        setThinkingMode('hide');
        toggleThinking();
        thought('Cal','ignored');
        assert.ok(a.hidden && b.hidden && !a.open);
        assert.equal(chatContainer.children.length,2);
        setThinkingMode('show');
        assert.ok(a.open && !a.hidden);
        activeThinking.delete('Ada');
        thought('Ada','new step');
        assert.ok(chatContainer.children[2].open);
        setThinkingMode('compact');
        assert.ok(!a.open && !a.hidden);
    `);
});

test('OAuth completion closes only its own waiting dialog and leaves failures readable', () => {
    const evaluate = surface('liteBridge');
    const app = read('App.js');
    const handler = app.slice(app.indexOf('case "oauth_chat_result":'), app.indexOf('case "oauth_browser":'));
    evaluate(`function receive(msg) { switch (msg.type) { ${handler} } }
        const modal = document.getElementById('command-output-modal');
        modal.style.display = 'flex';
        modal.dataset.owner = 'oauth';
        const result = ok => webEvents({ type: 'oauth_result', in_chat: true, ok })[0];
        receive(result(true));
        assert.equal(modal.style.display, 'none');
        assert.equal(notifications.pop(), result(true).content);
        modal.style.display = 'flex';
        receive(result(true));
        assert.equal(modal.style.display, 'flex');
        modal.dataset.owner = 'oauth';
        receive(result(false));
        assert.equal(modal.style.display, 'flex');
        assert.equal(document.getElementById('command-output-content').textContent, result(false).content);
    `);
});

test('preparation spinner survives parallel activity and clears without a synthetic turn', () => {
    const evaluate = surface();
    const app = read('App.js');
    const handler = app.slice(app.indexOf('case "agent_activity":'), app.indexOf('case "spinner":'));
    const render = app.slice(app.indexOf('function renderWorkingAgents()'), app.indexOf('function sendUIHaptic('));
    evaluate(`const agentActivities = new Map(), workingAgentsMap = new Map(), agentPhaseLabels = {compression:'Compressing', oauth_refresh:'Refreshing'};
        const workingIndicator = new Element(), workingText = new Element(), getAgentColor = () => '#fff';
        function startReactorAnimation() {}
        function stopReactorAnimation() {}
        ${render.replace(/\$\{scriptText\([^)]+\)\}/g, '"working"')}
        function receive(agent, phase) { const msg = {agent, phase}; switch ('agent_activity') { ${handler} } }
        receive('Rita','compression');
        receive('Leo','oauth_refresh');
        assert.equal(workingIndicator.style.display,'flex');
        assert.match(workingText.textContent,/Rita · Compressing.*Leo · Refreshing/);
        receive('Rita','');
        assert.equal(workingText.textContent,'Leo · Refreshing');
        receive('Leo','');
        assert.equal(workingIndicator.style.display,'none');
        assert.equal(workingAgentsMap.size,0);
    `);
});

test('shared composer masks only direct credential arguments', () => {
    const evaluate = surface('liteCommands');
    evaluate('const setAppearanceTheme = () => {};');
    evaluate(evaluate('liteCommands()'));
    evaluate(`
        for (const prefix of ['/edit api_key ', '/EDIT Rita api_key ', '/edit backup_api_key ',
                '/edit Rita backup_api_key ', '/settings embedding_api_key ', '/voice key ', '/team git ', '/team relay ', '/settings mesh_relay_url ']) {
            assert.equal(maskedCredentialCommand(prefix), '');
            assert.equal(maskedCredentialCommand(prefix + 'a'), prefix + '•');
            assert.equal(maskedCredentialCommand(prefix + 'abc-def'), prefix + '•••••••');
        }
        for (const prefix of ['/mcp add server ', '/edit base_url ', '/oauth ', '/edit apikey ', 'example /edit api_key ']) {
            assert.equal(maskedCredentialCommand(prefix + 'plain'), '');
        }
    `);
});

test('credential preview clears on deletion and rejected inline submission', () => {
    const evaluate = surface('liteCommands');
    evaluate(`const setAppearanceTheme = () => {}, cachedAgents = [], renderSuggestions = () => {};
        chatInput.style = {};
        chatInput.classList = new Element().classList;
        chatInput.addEventListener = () => {};
        chatInput.scrollHeight = 24;`);
    evaluate(evaluate('liteCommands()'));
    const app = read('App.js');
    evaluate(app.slice(app.indexOf('const credentialPreview ='), app.indexOf('function setPromptText(')));
    evaluate(`
        const command = '/edit api_key abc-def';
        chatInput.value = command;
        adjustTextareaHeight();
        assert.equal(chatInput.value, command);
        assert.equal(credentialPreview.value, '/edit api_key •••••••');
        assert.equal(chatInput.classList.contains('masked-command'), true);
        chatInput.value = '/edit api_key ';
        adjustTextareaHeight();
        assert.equal(credentialPreview.hidden, true);
        assert.equal(chatInput.classList.contains('masked-command'), false);
        chatInput.value = command;
        adjustTextareaHeight();
        assert.equal(runSlashCommand(command), true);
        assert.equal(chatInput.value, '');
        assert.equal(credentialPreview.value, '');
        assert.equal(credentialPreview.hidden, true);
        assert.equal(requests.length, 0);
    `);
});

test('team, workspace, relay and native IDE credential fields stay masked', () => {
    const app = read('App.js');
    for (const id of ['Remote', 'GitUser', 'GitPAT', 'WorkspaceRemote', 'WorkspaceUser', 'WorkspacePAT',
        'Relay', 'RelayUser', 'RelayPAT', 'Seed']) {
        assert.match(app, new RegExp('<input[^>]*type="password"[^>]*id="team-' + id + '"'));
    }
    for (const field of ['gitRemoteForm.url', 'gitRemoteForm.username', 'gitPAT']) {
        const input = app.split('<TextInput').find(chunk => chunk.split('/>')[0].includes('value={' + field + '}'));
        assert.ok(input?.split('/>')[0].includes(field === 'gitPAT' ? 'secureTextEntry ' : 'secureTextEntry={gitRemoteForm.managed}'), field);
    }
});

test('team picker and registered teams keep tap targets through delayed refresh in every locale', () => {
    const app = read('App.js');
    const section = (start, end) => app.slice(app.indexOf(start), app.indexOf(end, app.indexOf(start)));
    const source = section('function updateTeamRoster(', 'const btnTeamPill =') +
        section('function renderRegisteredTeams(', 'const teamFields =');
    for (const lang of ['en', 'bn', 'hi']) {
        const evaluate = surface('liteBridge');
        evaluate(`setUILanguage('${lang}');
            window.electronAPI = {escapeHtml: text => text};
            let cachedTeams = [];
            const closeAppearance = () => {};
        `);
        evaluate(evaluate('`' + source + '`'));
        evaluate(`
            const teams = [{ name: 'Default', path: '/a', is_active: true },
                { name: 'বাংলা', path: '/b', is_active: false }];
            const refresh = () => updateTeamRoster(webEvents({type:'response', action:'get_teams',
                ok:true, teams: teams.map(t => ({...t}))})[0].teams);
            refresh();
            const picker = document.getElementById('dropdown-teams-list');
            const cards = document.getElementById('teams-list-container');
            assert.equal(picker.children.length, 2);
            assert.equal(cards.children.length, 2);
            const row = picker.children[1], card = cards.children[1];
            refresh();
            assert.equal(picker.children[1], row);
            assert.equal(cards.children[1], card);
            row.onclick({ stopPropagation() {} });
            card.children[0].children[1].children[0].onclick();
            assert.equal(requests.length, 2);
            for (const request of requests) assert.deepEqual(requestForWebView(request),
                {action:'switch_team', path:'/b', name:'বাংলা'});
            teams[0].is_active = false;
            teams[1].is_active = true;
            refresh();
            assert.equal(document.getElementById('active-team-header-pill').innerText, 'বাংলা');
            assert.equal(cards.children[1].children[0].children[1].children[0].disabled, true);
        `);
    }
});

test('startup retries only the handshake, ignores superseded replies and requires consent to stop', async () => {
    const app = read('App.js');
    const block = (from, to) => app.slice(app.indexOf(from), app.indexOf(to, app.indexOf(from)));
    const evaluate = surface();
    evaluate(`
        let mounted = true, stops = 0, messageError = '', unlocked = false;
        const requestSequence = {current:0}, retryStartup = {current:null};
        const setInitError = value => { messageError = value; };
        const TermuxNative = {
            getLastCrashLog() {}, setupEnvironment() {}, startLiteBridge() {},
            stopUnresponsiveBridge() { stops++; },
            async sendToLite(line) { requests.push(JSON.parse(line)); }
        };
        ${block('let startupTimer, retryTimer;', 'const flushDrafts')}
        ${block('async function start(restart = false)', '\n    start();')}
        function reply(message) {
            ${block("if (message.type === 'response' && message.action === 'startup_status')", 'if (!message.ok || message.protocol')}
            unlocked = true;
            setInitError('');
            }
        }
        const fire = ms => { for (const [id,timer] of timers) if (timer.ms === ms) { timers.delete(id); timer(); } };
        setUILanguage('bn');
    `);
    await evaluate('start()');
    evaluate(`
        fire(5000);
        assert.deepEqual(requests, [{action:'startup_status',id:'1'},{action:'startup_status',id:'1'}]);
        fire(20000);
        assert.equal(messageError, catalog.bn.mobile_lite_startup_timeout);
        assert.equal(stops,0);
        const late = retryStartup.current;
        reply({type:'response',action:'startup_status',id:'1'});
        late();
        assert.equal(stops,0);
        assert.equal(messageError,'');
        unlocked = false;
    `);
    await evaluate('start()');
    evaluate('fire(20000); retryStartup.current()');
    await tick();
    evaluate(`
        assert.equal(stops,1);
        reply({type:'response',action:'startup_status',id:'2'});
        assert.equal(unlocked,false);
        reply({type:'response',action:'startup_status',id:'3'});
        assert.equal(unlocked,true);
        assert.equal(timers.size,0);
    `);
});

test('delayed team switches show progress and never replay the switch', () => {
    const app = read('App.js');
    const evaluate = surface('liteBridge');
    const send = app.slice(app.indexOf('let teamSwitchTimer;'), app.indexOf('function stripRichTags'));
    const receive = app.slice(app.indexOf('if (msg.team_switch_complete)'), app.indexOf('switch (msg.type)', app.indexOf('if (msg.team_switch_complete)')));
    evaluate(`
        window.electronAPI = {sendToBridge: request => requests.push(request)};
        const receive = msg => { ${receive} };
        setUILanguage('bn');
    `);
    evaluate(evaluate('`' + send.replaceAll('sendToBridge(', 'sendTeamRequest(').replace('electronAPI.sendTeamRequest', 'electronAPI.sendToBridge') + '`'));
    evaluate(`
        const change = {action:'switch_team',path:'/b'};
        sendTeamRequest(change);
        sendTeamRequest(change);
        assert.equal(requests.length,1);
        timers.get(teamSwitchTimer)();
        assert.equal(notifications.at(-1),catalog.bn.mobile_team_waiting);
        receive(webEvents({type:'response',action:'switch_team',ok:true,cleared:true,status:{}})[0]);
        assert.equal(teamSwitchTimer,null);
        sendTeamRequest(change);
        receive(webEvents({type:'response',action:'switch_team',ok:false,code:'engine_busy'})[0]);
        assert.equal(teamSwitchTimer,null);
        sendTeamRequest(change);
        timers.get(teamSwitchTimer)();
        timers.get(teamSwitchTimer)();
        assert.equal(notifications.at(-1),catalog.bn.mobile_team_no_reply);
        assert.equal(requests.at(-1).action,'get_teams');
        assert.equal(requests.length,4);
    `);
});
