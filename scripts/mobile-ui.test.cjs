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
    for (const name of ['uiText', ...modules]) {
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
                const classes = new Set();
                this.classList = {
                    toggle(name, enabled) { if (enabled) classes.add(name); else classes.delete(name); },
                    contains(name) { return classes.has(name); },
                    remove(name) { classes.delete(name); },
                };
                this.isConnected = true;
            }
            setAttribute(key, value) { this.attributes[key] = value; }
            appendChild(child) { this.children.push(child); return child; }
            replaceChildren(...children) { this.children = children; }
            querySelector(selector) { return this.children.find(node => node.attributes?.['aria-pressed'] === 'true'); }
            querySelectorAll() { return []; }
            closest() { return scrollBody; }
            add(child) { this.appendChild(child); }
            addEventListener() {}
            getBoundingClientRect() { return { top: 10, bottom: 100, left: 120, width: 55, height: 90 }; }
        }
        const nodes = new Map(), scrollBody = new Element(), requests = [], notifications = [], animations = [];
        const document = {
            documentElement: new Element(), head: new Element(), createElement: () => new Element(),
            getElementById(id) { if (!nodes.has(id)) nodes.set(id, new Element()); return nodes.get(id); },
            startViewTransition(change) { animations.push('circle'); change(); },
            fonts: { load() { return Promise.resolve(); }, add(face) { notifications.push(face.family); } },
        };
        const window = { innerWidth: 360, innerHeight: 760, ReactNativeWebView: {
            postMessage(raw) { notifications.push(JSON.parse(raw)); },
        }};
        const localStorage = new Map();
        localStorage.getItem = localStorage.get.bind(localStorage);
        localStorage.setItem = localStorage.set.bind(localStorage);
        const chatInput = { blur() {} }, chatContainer = new Element(), ideExecutions = new Map(), ideRoot = { hidden: true };
        const ideActive = null;
        const requestAnimationFrame = () => {}, cancelAnimationFrame = () => {};
        const setTimeout = () => 1, clearTimeout = () => {};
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

test('the original header toggle preserves team accent and reveals brightness in a circle', async () => {
    const evaluate = surface('chatMedia', 'appearanceView');
    evaluate('let shell; const terminalPanel = { hidden: true };');
    evaluate(evaluate('chatMediaView()'));
    evaluate(evaluate('appearanceView()'));
    evaluate(`
        const root = document.documentElement;
        updateAppearanceTeam('/team', '/workspace');
        receiveAppearance({ value: requests.at(-1).value, ok: true, theme: 'default-light', custom: {},
            fonts: { header: 'Inter', body: 'fonts/readable.woff2', code: 'JetBrains Mono' } });
        assert.equal(root.dataset.theme, 'dark');
        assert.equal(document.getElementById('theme-moon-icon').style.display, 'none');
        const accent = root.style['--brand-teal'], surface = root.style['--bg-base'];
        document.getElementById('btn-theme-toggle').onclick({ currentTarget: document.getElementById('btn-theme-toggle') });
        assert.equal(root.dataset.theme, 'light');
        assert.notEqual(root.style['--bg-base'], surface);
        assert.equal(root.style['--brand-teal'], accent);
        assert.equal(appearanceOpen(), false);
        assert.equal(animations.at(-1), 'circle');
        assert.equal(document.getElementById('theme-sun-icon').style.display, 'none');
        assert.equal(document.head.children.some(link => link.href.startsWith('https://fonts.googleapis.com/') && link.href.includes('Inter')), true);
        const font = requests.find(request => request.operation === 'font');
        assert.equal(font.path, 'fonts/readable.woff2');
        assert.equal(font.workspace, '/workspace');
        receiveChatMedia({ value: font.value, ok: true, data: 'data:font/woff2;base64,d09GMg==' });
        openAppearance('fonts');
        assert.equal(appearanceTab, 'fonts');
        assert.equal(document.getElementById('appearance-header').value, 'Inter');
        assert.equal(document.getElementById('appearance-body').value, 'fonts/readable.woff2');
        assert.equal(document.getElementById('appearance-code').value, 'JetBrains Mono');
    `);
    await tick();
    evaluate(`assert.equal(notifications.includes('FederaideFont1'), true)`);
    assert.match(read('appearanceView.js'), /grid-template-rows:\s*auto auto minmax\(0, 1fr\)/);
    assert.match(read('App.js'), /vt-circle-reveal 900ms cubic-bezier/);
});

test('an Android PDF renderer failure retries the same page through Fedlite', async () => {
    const evaluate = surface('chatMedia');
    evaluate(evaluate('chatMediaView()'));
    evaluate(`
        const parent = new Element();
        attachChatPDF(parent, 'Report #1.pdf', true, '/workspace');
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
