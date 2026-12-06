import { scriptText } from './uiText';

export const terminalView = () => `
        const appMain = document.getElementById('app-main');
        const terminalPanel = document.getElementById('terminal-panel');
        const terminalScreen = document.getElementById('terminal-screen');
        const terminalStatus = document.getElementById('terminal-status');
        const terminalLocation = document.getElementById('terminal-location');
        const terminalStop = document.getElementById('terminal-stop');
        const terminalExpand = document.getElementById('terminal-expand');
        const terminalStart = document.getElementById('terminal-start');
        let shell;
        let shellFit;
        let shellID;
        let shellOpening = false;
        let fitFrame;

        function fitTerminal() {
            cancelAnimationFrame(fitFrame);
            fitFrame = requestAnimationFrame(() => {
                if (!terminalPanel.hidden && terminalScreen.clientWidth && terminalScreen.clientHeight) shellFit?.fit();
            });
        }

        function writeShell(text) {
            if (!shellID) return;
            const chars = Array.from(text);
            for (let i = 0; i < chars.length; i += 8192) {
                sendToBridge({ action: 'terminal_write', session_id: shellID, text: chars.slice(i, i + 8192).join('') });
            }
        }

        function startShell() {
            if (!shell || shellOpening || shellID) return;
            shellFit.fit();
            shellOpening = true;
            terminalStart.hidden = true;
            terminalStatus.textContent = ${scriptText('mobile_lite_terminal_starting')};
            sendToBridge({ action: 'terminal_open', cols: shell.cols, rows: shell.rows });
        }

        function showTerminal(fullscreen = false) {
            if (!window.Terminal || !window.FitAddon) {
                appendLog(${scriptText('mobile_lite_terminal_unavailable')}, false);
                return;
            }
            chatInput.blur();
            terminalPanel.hidden = false;
            setTerminalFullscreen(fullscreen);
            if (!shell) {
                window.Terminal.strings.promptLabel = ${scriptText('mobile_lite_terminal_input_label')};
                window.Terminal.strings.tooMuchOutput = ${scriptText('mobile_lite_terminal_accessible_output')};
                shell = new window.Terminal({
                    fontFamily: 'monospace', fontSize: 13, lineHeight: 1.17,
                    scrollback: 3000, cursorBlink: true, allowProposedApi: false,
                    theme: { background: '#10151c', foreground: '#e6edf3', cursor: '#4adbd0',
                        selectionBackground: '#31505b' },
                });
                shellFit = new window.FitAddon.FitAddon();
                shell.loadAddon(shellFit);
                shell.open(terminalScreen);
                shell.options.linkHandler = { activate() {} };
                shell.onData(writeShell);
                shell.onBinary(data => {
                    if (shellID) sendToBridge({ action: 'terminal_write', session_id: shellID, data: btoa(data) });
                });
                shell.onResize(({ cols, rows }) => {
                    if (shellID) sendToBridge({ action: 'terminal_resize', session_id: shellID, cols, rows });
                });
                new ResizeObserver(fitTerminal).observe(terminalScreen);
                startShell();
            }
            fitTerminal();
        }

        function setTerminalFullscreen(fullscreen) {
            appMain.classList.toggle('terminal-mode', fullscreen);
            terminalPanel.classList.toggle('terminal-expanded', fullscreen);
            terminalExpand.textContent = fullscreen ? ${scriptText('mobile_lite_terminal_inline')} : ${scriptText('mobile_lite_terminal_expand')};
            if (fullscreen) {
                appMain.appendChild(terminalPanel);
            } else {
                hideWelcomeHero();
                chatContainer.appendChild(terminalPanel);
                chatContainer.scrollTop = chatContainer.scrollHeight;
            }
            fitTerminal();
        }

        function hideTerminal() {
            terminalPanel.hidden = true;
            shell?.blur();
            appMain.classList.remove('terminal-mode');
            terminalPanel.classList.remove('terminal-expanded');
            appMain.appendChild(terminalPanel);
        }

        terminalExpand.onclick = () => setTerminalFullscreen(!appMain.classList.contains('terminal-mode'));
        terminalStart.onclick = startShell;
        document.getElementById('terminal-hide').onclick = hideTerminal;
        document.getElementById('terminal-keyboard').onclick = () => shell?.focus();
        terminalStop.onclick = () => {
            if (!shellID) return;
            terminalStop.disabled = true;
            sendToBridge({ action: 'terminal_close', session_id: shellID });
        };
        terminalPanel.querySelectorAll('[data-terminal-key]').forEach(button => {
            button.addEventListener('pointerdown', event => event.preventDefault());
            button.onclick = () => {
                const keys = { controlC: '\\x03', controlD: '\\x04', tab: '\\t', escape: '\\x1b',
                    up: '\\x1b[A', down: '\\x1b[B', left: '\\x1b[D', right: '\\x1b[C' };
                writeShell(keys[button.dataset.terminalKey]);
            };
        });

        function receiveTerminalEvent(msg) {
            if (msg.type === 'terminal_started') {
                if (!shell) return;
                shellID = msg.session_id;
                shellOpening = false;
                terminalStart.hidden = true;
                terminalStop.disabled = false;
                const folder = (msg.workspace || '').split('/').filter(Boolean).pop();
                const executable = (msg.executable || '').split('/').pop();
                terminalLocation.textContent = [folder, executable].filter(Boolean).join(' · ');
                terminalLocation.title = msg.workspace || '';
                terminalStatus.textContent = '';
                document.getElementById('terminal-changes').replaceChildren();
                shell.options.disableStdin = false;
                const { cols, rows } = shell;
                sendToBridge({ action: 'terminal_resize', session_id: shellID, cols, rows });
                fitTerminal();
            } else if (msg.type === 'terminal_output' && msg.session_id === shellID) {
                shell?.write(Uint8Array.from(atob(msg.data), char => char.charCodeAt(0)));
            } else if (msg.type === 'terminal_exited' && msg.session_id === shellID) {
                shellID = undefined;
                shell.options.disableStdin = true;
                terminalStop.disabled = true;
                terminalStart.hidden = false;
                terminalStatus.textContent = ${scriptText('mobile_lite_terminal_exited')};
            } else if (msg.type === 'terminal_action_result' && !msg.ok) {
                if (msg.action === 'terminal_open') {
                    shellOpening = false;
                    terminalStart.hidden = false;
                }
                if (msg.action === 'terminal_close' && shellID) terminalStop.disabled = false;
                terminalStatus.textContent = msg.error;
            }
        }
`;
