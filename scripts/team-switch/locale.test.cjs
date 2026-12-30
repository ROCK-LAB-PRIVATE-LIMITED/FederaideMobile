const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const os = require('node:os');
const vm = require('node:vm');
const { spawn } = require('node:child_process');
const { createInterface } = require('node:readline');
const { once } = require('node:events');
const { JSDOM, VirtualConsole } = require('jsdom');
const { parseCatalog } = require('../parseCatalog');

const read = name => fs.readFileSync(path.resolve(__dirname, '../..', name), 'utf8');

// Run the actual WebView template and command translator without React Native.
function client() {
    const context = vm.createContext({
        catalog: parseCatalog(read('assets/ui_text_mobile.csv')),
        fedliteThemes: JSON.parse(read('bridge/theme-palettes.json')),
        nativeApplicationVersion: 'test', rendererScripts: [],
    });
    for (const name of ['uiText', 'liteBridge', 'liteCommands', 'automationView', 'rgbPicker',
        'mobileSurfaces', 'terminalView', 'freshChat', 'chatActivity', 'chatMediaViewer', 'chatMedia',
        'voiceWaterfall', 'functionKeys', 'backgroundActivity', 'innerLifeView', 'ideCsv', 'ideFileIcons',
        'ideGitView', 'ideView', 'appearanceView', 'onboardingPersonas']) {
        const source = read(name + '.js').replace(/^import .*;\n/gm, '');
        const names = Array.from(source.matchAll(/^export (?:const|function|let) (\w+)/gm), match => match[1]);
        const code = source.replace(/^export /gm, '');
        vm.runInContext(name === 'uiText' ? code : '{' + code + '\nObject.assign(globalThis, {' + names.join(',') + '})}', context);
    }
    const app = read('App.js');
    return vm.runInContext(app.slice(app.indexOf('const createClientHTML ='), app.indexOf('function NativeModalMotion')) +
        '\n({createClientHTML, setUILanguage, requestForWebView, webEvents})', context);
}

test('English → Bengali → switch teams → cold launch → switch back from Teams', { timeout: 60000 }, async t => {
    const home = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'fed-teams-')));
    let bridge, lines, dom, ui, id = 0;
    const errors = [];
    t.after(() => {
        dom?.window.close();
        bridge?.kill('SIGKILL');
        fs.rmSync(home, { recursive: true, force: true });
    });
    async function request(fields) {
        const key = String(++id);
        bridge.stdin.write(JSON.stringify({ ...fields, id: key, password: 'fixture' }) + '\n');
        for (;;) {
            const line = await lines.next();
            assert.ok(!line.done, 'bridge exited during ' + fields.action);
            const reply = JSON.parse(line.value);
            if (reply.type !== 'response' || reply.id !== key) continue;
            assert.ok(reply.ok, fields.action + ' failed ' + reply.code);
            return reply;
        }
    }
    async function boot(fresh) {
        bridge = spawn(process.env.TEST_BRIDGE, [], { cwd: home, env: { HOME: home, PATH: process.env.PATH, TMPDIR: home } });
        lines = createInterface({input: bridge.stdout})[Symbol.asyncIterator]();
        const startup = await request({action:'startup_status'});
        assert.equal(startup.needs_password_setup, fresh);
        if (!fresh) assert.equal(startup.ui_language, 'bn');
        ui = client();
        ui.setUILanguage(startup.ui_language || 'en');
        return request({action: fresh ? 'keyring_initialize' : 'keyring_unlock'});
    }
    async function stop() {
        dom.window.close();
        const exit = once(bridge, 'exit');
        bridge.stdin.end();
        assert.equal((await exit)[0], 0);
    }
    const queue = [], sent = [];
    function render(lang) {
        dom?.window.close();
        const virtualConsole = new VirtualConsole();
        for (const name of ['jsdomError','error']) virtualConsole.on(name, (...args) => errors.push(args.join(' ')));
        dom = new JSDOM(ui.createClientHTML(), { virtualConsole, runScripts:'dangerously',
            pretendToBeVisual:true, url:'https://federaide-mobile.invalid/', beforeParse(w) {
                w.matchMedia = () => ({matches:false, addEventListener() {}});
                w.ResizeObserver = w.IntersectionObserver = class { observe() {} disconnect() {} };
                w.HTMLCanvasElement.prototype.getContext = () => new Proxy({}, {get:()=>()=>({addColorStop(){}})});
                w.HTMLElement.prototype.scrollTo = w.scrollTo = () => {};
                w.ReactNativeWebView = {postMessage(raw) {
                    const message = JSON.parse(raw);
                    if (message.action) queue.push(message);
                }};
            }});
        assert.equal(dom.window.document.documentElement.lang, lang);
    }
    const el = id => dom.window.document.getElementById(id);
    async function drain() {
        await new Promise(resolve => setTimeout(resolve, 150));
        while (queue.length) {
            const payload = ui.requestForWebView(queue.shift());
            if (!payload) continue;
            sent.push(payload.action);
            const reply = await request(payload);
            if (reply.action === 'set_ui_language') {
                assert.ok(ui.setUILanguage(reply.data.ui_language));
                render('bn');
                await new Promise(resolve => setTimeout(resolve, 150));
                queue.push({action:'get_current_chat'});
            }
            for (const event of ui.webEvents(reply)) dom.window.__receiveFromBridge(JSON.stringify(event));
        }
        assert.deepEqual(errors, []);
    }
    const initial = await boot(true);
    const first = initial.status.team;
    const addAgent = name => request({ action: 'save_agent_data', is_new: true, agent: {
        name, model: 'test-model', base_url: 'https://chatgpt.com/backend-api/codex', api_key: 'CHATGPT_OAUTH_ACTIVE'
    } });
    await addAgent('Alice');
    const second = path.join(home, 'bravo');
    const third = path.join(home, 'Team3');
    for (const [name, folder] of [['Bravo',second],['Team3',third]]) {
        await request({action:'save_team', name, path:folder});
        await addAgent(name === 'Bravo' ? 'Rita' : 'Maya');
    }
    await request({action:'switch_team',path:third});
    render('en');
    await drain();
    el('chat-input').value = '/settings language';
    el('btn-send').click();
    el('command-language-options').children[1].click();
    await drain();
    assert.ok(sent.includes('set_ui_language'));
    el('btn-tray-teams').click();
    await drain();
    assert.equal(el('teams-list-container').children.length, 3);
    el('teams-modal').querySelector('.modal-actions button').click();
    el('btn-team-pill').click();
    await drain();
    const rows = el('dropdown-teams-list').children;
    assert.equal(rows.length,3);
    Array.from(rows).find(row => row.textContent.includes('Bravo')).click();
    await drain();
    assert.equal((await request({action:'get_status'})).status.team, second);
    assert.equal(el('active-team-header-pill').innerText, 'Bravo');
    el('btn-tray-teams').click();
    await drain();
    assert.equal(el('teams-list-container').children.length, 3);
    assert.ok(Array.from(rows).find(row => row.classList.contains('active')).textContent.includes('Bravo'));
    el('teams-modal').querySelector('.modal-actions button').click();
    el('btn-team-pill').click();
    await drain();
    Array.from(rows).find(row => row.textContent.includes('Team3')).click();
    await drain();
    assert.equal(el('header-agent-name').innerText, 'Maya');
    await stop();
    const unlock = await boot(false);
    assert.equal(unlock.status.team, third);
    render('bn');
    assert.equal(el('header-agent-name').textContent.trim(), '…');
    await request({action:'voice_set_enabled',enabled:true});
    await request({action:'voice_get'});
    for (const event of ui.webEvents(unlock)) dom.window.__receiveFromBridge(JSON.stringify(event));
    await drain();
    assert.equal(el('header-agent-name').innerText, 'Maya');
    el('btn-team-pill').click();
    await drain();
    const picker = el('dropdown-teams-list');
    assert.equal(picker.children.length, 3);
    Array.from(picker.children).find(row => row.textContent.includes('Bravo')).click();
    await drain();
    assert.equal(el('header-agent-name').innerText, 'Rita');
    for (const nomem of [true, false]) {
        el('btn-header-new-chat').click();
        await drain();
        assert.equal((await request({action:'get_status'})).status.is_nomem, nomem);
        assert.equal(el('status-nomem-badge').hidden, !nomem);
    }
    el('btn-tray-teams').click();
    await drain();
    const cards = el('teams-list-container').children;
    assert.equal(cards.length,3);
    assert.equal(el('active-team-header-pill').innerText,'Bravo');
    cards[0].querySelector('button').click();
    await drain();
    assert.equal((await request({action:'get_status'})).status.team, first);
    assert.equal(el('active-team-header-pill').innerText, 'Default');
    assert.equal(sent.filter(action => action === 'switch_team').length, 4);
    await stop();
});
