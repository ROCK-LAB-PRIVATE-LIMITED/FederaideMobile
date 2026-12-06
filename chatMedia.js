import { scriptTextMap } from './uiText';

export const chatMediaView = () => String.raw`
        const chatMediaText = ${scriptTextMap('mobile_media_')};
        const chatMediaRequests = new Map();
        const chatImageRequests = new Map();
        let chatMediaSequence = 0;
        let chatWorkspace = '';
        const imageDataURL = /^data:image\/(?:png|jpe?g|gif|webp|bmp|x-icon|avif);base64,[A-Za-z0-9+/=\s]+$/i;
        const imagePath = /\.(?:png|jpe?g|gif|webp|bmp|ico|avif)(?:[?#].*)?$/i;
        const chatImageObserver = typeof IntersectionObserver === 'function' ? new IntersectionObserver(records => {
            for (const {target, isIntersecting} of records) {
                if (!target.isConnected || isIntersecting) chatImageObserver.unobserve(target);
                if (target.isConnected && isIntersecting && !target.hasAttribute('src')) hydrateChatImage(target);
            }
        }, { rootMargin: '200px' }) : null;

        function requestChatMedia(path, operation, page = 0) {
            const value = String(++chatMediaSequence);
            return new Promise(resolve => {
                const timer = setTimeout(() => {
                    chatMediaRequests.delete(value);
                    resolve(null);
                }, operation === 'pdf' ? 120000 : 30000);
                chatMediaRequests.set(value, message => { clearTimeout(timer); resolve(message.ok ? message : null); });
                sendToBridge({ action: 'chat_media', path, operation, page, value, workspace: chatWorkspace });
            });
        }

        function receiveChatMedia(message) {
            const resolve = chatMediaRequests.get(message.value);
            chatMediaRequests.delete(message.value);
            resolve?.(message);
        }

        function loadChatImage(path) {
            const key = JSON.stringify([chatWorkspace, path]);
            let request = chatImageRequests.get(key);
            if (!request) {
                request = requestChatMedia(path, 'image').then(message => {
                    if (!message) chatImageRequests.delete(key);
                    return message?.data || '';
                });
                chatImageRequests.set(key, request);
                if (chatImageRequests.size > 18) chatImageRequests.delete(chatImageRequests.keys().next().value);
            }
            return request;
        }

        function extractChatImages(text, markdown = false) {
            const images = new Set();
            const remember = (source, match) => {
                source = source.trim();
                if (imageDataURL.test(source) || /^https:\/\//i.test(source) ||
                    (!/^[a-z][a-z0-9+.-]*:/i.test(source) && !source.startsWith('//') && imagePath.test(source))) {
                    images.add(source);
                    return '';
                }
                return match;
            };
            let plain = (text || '').replace(/\[(?:ImageBase64|Attached Image):\s*([^\]]+)\]/g, (match, source) =>
                source.trim() === '<data_transmitted>' ? '' : remember(source, match));
            if (markdown) plain = plain.replace(/!\[[^\]]*\]\((<?[^)\n]+>?)\)/g, (match, source) =>
                remember(source.replace(/^<|>$/g, ''), match));
            return { text: plain, images: [...images] };
        }

        function attachChatImage(image, source) {
            if (!source) return;
            if (imageDataURL.test(source) || /^https:\/\//i.test(source)) {
                image.src = source;
            } else if (!/^[a-z][a-z0-9+.-]*:/i.test(source) && !source.startsWith('//')) {
                image.chatAssetPath = source;
                if (chatImageObserver) chatImageObserver.observe(image);
                else hydrateChatImage(image);
            }
        }

        function hydrateChatImage(image) {
            loadChatImage(image.chatAssetPath).then(data => { if (data && image.isConnected) image.src = data; });
        }

        function appendChatImages(parent, sources) {
            const seen = new Set(Array.from(parent.querySelectorAll('img[data-chat-image]'), image => image.chatSource));
            for (const source of sources) {
                if (!source || seen.has(source)) continue;
                const image = document.createElement('img');
                image.className = 'chat-media-image';
                image.alt = chatMediaText.image;
                image.loading = 'lazy';
                image.dataset.chatImage = '';
                image.chatSource = source;
                parent.appendChild(image);
                attachChatImage(image, source);
                seen.add(source);
            }
        }

        function resolveMarkdownImages(body) {
            for (const image of body.querySelectorAll('img[src]')) {
                const source = image.getAttribute('src');
                if (!source) continue;
                image.classList.add('chat-media-image');
                image.dataset.chatImage = '';
                image.chatSource = source;
                image.loading = 'lazy';
                if (!image.alt) image.alt = chatMediaText.image;
                image.removeAttribute('src');
                attachChatImage(image, source);
            }
            for (const link of body.querySelectorAll('a[href]')) {
                const path = link.getAttribute('href');
                if (path && !/^(?:[a-z][a-z0-9+.-]*:|\/\/)/i.test(path) && /\.pdf$/i.test(path)) {
                    attachChatPDF(body, path);
                }
            }
        }

        function chatAttachmentPaths(text) {
            const paths = [];
            for (const match of text.matchAll(/(?:^|\s)&((?:\\ |\S)+)/g)) {
                const path = match[1].replace(/\\ /g, ' ');
                if (imagePath.test(path) || /\.pdf$/i.test(path)) paths.push(path);
            }
            return paths;
        }

        function attachChatPDF(parent, path, expanded = false) {
            if (!path) return;
            const exists = Array.from(parent.querySelectorAll('[data-chat-pdf]')).some(node => node.dataset.chatPdf === path);
            if (exists) return;
            const wrapper = document.createElement(expanded ? 'div' : 'details');
            wrapper.className = 'chat-pdf';
            wrapper.dataset.chatPdf = path;
            if (!expanded) activityText(wrapper, formatMobileText(chatMediaText.open_pdf, { file: path.split('/').pop() }), 'summary');
            const pages = activityText(wrapper, '');
            parent.appendChild(wrapper);
            let started = false;
            async function start() {
                if (started) return;
                started = true;
                pages.textContent = chatMediaText.loading_pdf;
                const first = await requestChatMedia(path, 'pdf');
                if (!wrapper.isConnected) return;
                pages.replaceChildren();
                if (!first?.total || !imageDataURL.test(first.data || '')) {
                    activityText(pages, chatMediaText.pdf_failed);
                    return;
                }
                const observer = typeof IntersectionObserver === 'function' ? new IntersectionObserver(items => {
                    for (const {target, isIntersecting} of items) {
                        if (!target.isConnected) { observer.unobserve(target); continue; }
                        if (!isIntersecting) continue;
                        observer.unobserve(target);
                        fillPage(target, Number(target.dataset.page));
                    }
                }, { rootMargin: '300px' }) : null;

                async function fillPage(page, index, existing = null) {
                    const image = existing || await requestChatMedia(path, 'pdf', index);
                    if (!page.isConnected) return;
                    page.replaceChildren();
                    if (!imageDataURL.test(image?.data || '')) {
                        activityText(page, chatMediaText.pdf_failed);
                        return;
                    }
                    const picture = document.createElement('img');
                    picture.className = 'chat-media-image';
                    picture.alt = formatMobileText(chatMediaText.pdf_page, { page: index + 1, total: first.total });
                    picture.width = image.width;
                    picture.height = image.height;
                    picture.src = image.data;
                    page.appendChild(picture);
                }

                for (let index = 0; index < first.total; index++) {
                    const page = activityText(pages, '', 'div');
                    page.dataset.page = index;
                    page.className = 'chat-pdf-page';
                    page.style.aspectRatio = first.width + ' / ' + first.height;
                    if (index === 0) fillPage(page, index, first);
                    else if (observer) observer.observe(page);
                    else await fillPage(page, index);
                }
            }
            if (expanded) start();
            else wrapper.ontoggle = () => { if (wrapper.open) start(); };
        }

        function toolPDFPath(name, output) {
            if (name === 'renderpdf') {
                return output.match(/^Successfully rendered PDF to (.+\.pdf) \(\d+ page\(s\),/mi)?.[1] || '';
            }
            return '';
        }
`;
