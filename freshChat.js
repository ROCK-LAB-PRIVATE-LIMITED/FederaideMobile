import { htmlText, scriptTextMap } from './uiText';

const icons = {
    research: '<circle cx="10" cy="10" r="7"/><path d="m15 15 6 6M7 12v-2m3 2V7m3 5V9"/>',
    game: '<path d="M8 6h8c3 0 4 2 5 8l.5 3a2.4 2.4 0 0 1-4.2 2L15 16H9l-2.3 3a2.4 2.4 0 0 1-4.2-2l.5-3c1-6 2-8 5-8Z"/><path d="M6 11h4m-2-2v4m7-1h.1m2-2h.1"/>',
    next: '<path d="M20 11a8 8 0 1 0-2 6M20 4v7h-7"/>',
};
const icon = name => `<svg aria-hidden="true" viewBox="0 0 24 24" width="22" height="22"
    fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">${icons[name]}</svg>`;

function card(kind, label, next) {
    return `<div class="starter-card">
        <button id="starter-${kind}" type="button" class="starter-pick">
            <span class="starter-icon">${icon(kind)}</span>
            <span><strong>${htmlText(label)}</strong>
                <span class="starter-example" id="starter-${kind}-idea" aria-live="polite"></span>
            </span>
        </button>
        <button id="starter-${kind}-next" type="button" class="starter-next"
            title="${htmlText(next)}" aria-label="${htmlText(next)}">${icon('next')}</button>
    </div>`;
}

export const freshChatMarkup = () => `
    <div class="welcome-hero" id="welcome-hero">
        <header>
            <h1 id="starter-title"></h1>
            <p id="starter-subtitle"></p>
        </header>
        ${card('research', 'mobile_deep_research', 'mobile_starter_next_research')}
        ${card('game', 'mobile_starter_make_game', 'mobile_starter_next_game')}
    </div>`;

export const freshChatScript = () => `
    const refreshFreshChat = (() => {
        const copy = ${scriptTextMap('mobile_starter_')};
        // Draw without replacement so all ideas are reachable by tapping Next.
        function deck(prefix) {
            const keys = Object.keys(copy).filter(key => key.startsWith(prefix));
            let remaining = [], previous;
            return () => {
                if (!remaining.length) remaining = keys.slice();
                let index = Math.floor(Math.random() * remaining.length);
                if (remaining[index] === previous) index = (index + 1) % remaining.length;
                previous = remaining.splice(index, 1)[0];
                return previous;
            };
        }
        const greeting = deck('title_');
        let lastPrompt = '';
        function bind(kind) {
            const draw = deck(kind + '_idea_');
            const idea = document.getElementById('starter-' + kind + '-idea');
            const next = () => { idea.textContent = copy[draw()]; };
            document.getElementById('starter-' + kind + '-next').onclick = next;
            document.getElementById('starter-' + kind).onclick = () => {
                const prompt = copy[kind + '_prompt'].replace('{idea}', idea.textContent);
                const draft = chatInput.value;
                const value = draft.trim() && draft !== lastPrompt ? draft.trimEnd() + '\\n\\n' + prompt : prompt;
                if (!draft.endsWith(prompt)) {
                    setPromptText(value);
                    lastPrompt = value === prompt ? prompt : '';
                    chatInput.dispatchEvent(new Event('input', { bubbles: true }));
                } else chatInput.focus();
            };
            return next;
        }
        const research = bind('research'), game = bind('game');
        return () => {
            const key = greeting();
            document.getElementById('starter-title').textContent = copy[key];
            document.getElementById('starter-subtitle').textContent = copy[key.replace('title_', 'subtitle_')];
            lastPrompt = '';
            research();
            game();
        };
    })();
    refreshFreshChat();
`;
