// Shared by inline chat images and every page of an inline PDF.
export const chatMediaViewer = () => String.raw`
        let chatViewer = null;

        function closeChatViewer() {
            if (!chatViewer) return false;
            const viewer = chatViewer;
            chatViewer = null;
            clearTimeout(viewer.hold);
            viewer.root.remove();
            window.ReactNativeWebView?.postMessage(JSON.stringify({ type: '_chat_media_viewer', open: false }));
            return true;
        }

        function bindChatMediaViewer(image, open) {
            let pointer = null, timer, suppressClick = false;
            const cancel = () => { clearTimeout(timer); pointer = null; };
            image.addEventListener('pointerdown', event => {
                if (event.isPrimary === false || event.button !== 0) return;
                suppressClick = false;
                pointer = event;
                timer = setTimeout(() => {
                    if (!image.isConnected) return;
                    suppressClick = true;
                    open();
                    cancel();
                }, 470);
            });
            image.addEventListener('pointermove', event => {
                if (pointer?.pointerId === event.pointerId &&
                    Math.hypot(event.clientX - pointer.clientX, event.clientY - pointer.clientY) > 10) cancel();
            });
            for (const type of ['pointerup', 'pointercancel', 'pointerleave']) image.addEventListener(type, cancel);
            image.addEventListener('contextmenu', event => event.preventDefault());
            image.addEventListener('click', event => {
                if (!suppressClick) return;
                event.preventDefault();
                event.stopImmediatePropagation();
                suppressClick = false;
            }, true);
            image.tabIndex = 0;
            image.addEventListener('keydown', event => {
                if (event.key === 'Enter' && !event.defaultPrevented) {
                    event.preventDefault();
                    open();
                }
            });
        }

        function openChatViewer(total, initialIndex, loadPage, share, pdf = false) {
            closeChatViewer();
            document.activeElement?.blur();
            const root = document.createElement('div');
            root.className = 'chat-media-viewer';
            root.setAttribute('role', 'dialog');
            root.setAttribute('aria-modal', 'true');
            root.setAttribute('aria-label', pdf ? chatMediaText.view_pdf : chatMediaText.view_image);
            const header = activityText(root, '', 'header');
            function button(parent, label, action) {
                const control = activityText(parent, label, 'button');
                control.type = 'button';
                control.onclick = action;
                return control;
            }
            const close = button(header, chatMediaText.close, closeChatViewer);
            const position = activityText(header, '');
            position.setAttribute('aria-live', 'polite');
            if (share) button(header, pdf ? chatMediaText.share_pdf_options : chatMediaText.share_image, () => share(viewer.index));
            const viewport = activityText(root, '');
            viewport.className = 'chat-media-viewport';
            const picture = document.createElement('img');
            picture.draggable = false;
            viewport.appendChild(picture);
            const message = activityText(viewport, '');
            message.className = 'chat-media-viewer-status';
            const viewer = { root, index: initialIndex, hold: 0 };
            let previous, next;
            if (total > 1) {
                const navigation = activityText(root, '', 'footer');
                previous = button(navigation, chatMediaText.previous_page, () => show(viewer.index - 1));
                next = button(navigation, chatMediaText.next_page, () => show(viewer.index + 1));
            }
            chatViewer = viewer;
            document.body.appendChild(root);
            window.ReactNativeWebView?.postMessage(JSON.stringify({ type: '_chat_media_viewer', open: true }));
            close.focus({ preventScroll: true });

            let scale = 1, x = 0, y = 0, request = 0;
            const pointers = new Map();
            let gesture;
            const point = event => ({ x: event.clientX, y: event.clientY });
            const distance = (a, b) => Math.hypot(a.x - b.x, a.y - b.y);
            const center = (a, b) => {
                const rect = viewport.getBoundingClientRect();
                return { x: (a.x + b.x) / 2 - rect.left - rect.width / 2,
                    y: (a.y + b.y) / 2 - rect.top - rect.height / 2 };
            };
            function transform() {
                const horizontal = Math.max(0, (picture.offsetWidth * scale - viewport.clientWidth) / 2);
                const vertical = Math.max(0, (picture.offsetHeight * scale - viewport.clientHeight) / 2);
                x = Math.max(-horizontal, Math.min(horizontal, x));
                y = Math.max(-vertical, Math.min(vertical, y));
                picture.style.transform = 'translate(' + x + 'px,' + y + 'px) scale(' + scale + ')';
            }
            async function show(index) {
                if (index < 0 || index >= total) return;
                viewer.index = index;
                scale = 1;
                x = y = 0;
                transform();
                const id = ++request;
                const label = pdf ? formatMobileText(chatMediaText.pdf_page, { page: index + 1, total }) : chatMediaText.image;
                picture.alt = label;
                position.textContent = pdf ? label : '';
                if (previous) previous.disabled = index === 0;
                if (next) next.disabled = index + 1 === total;
                picture.hidden = true;
                message.hidden = false;
                message.textContent = pdf ? chatMediaText.loading_pdf : chatMediaText.loading_image;
                try {
                    const source = await loadPage(index);
                    if (chatViewer !== viewer || id !== request) return;
                    if (!source) throw new Error('missing preview');
                    picture.onload = () => {
                        if (chatViewer !== viewer || id !== request) return;
                        picture.hidden = false;
                        message.hidden = true;
                        transform();
                    };
                    picture.onerror = () => {
                        if (chatViewer === viewer && id === request) {
                            picture.hidden = true;
                            message.hidden = false;
                            message.textContent = pdf ? chatMediaText.pdf_unavailable : chatMediaText.image_failed;
                        }
                    };
                    picture.src = source;
                    if (picture.complete && picture.naturalWidth) picture.onload();
                } catch (_) {
                    if (chatViewer === viewer && id === request) {
                        message.textContent = pdf ? chatMediaText.pdf_unavailable : chatMediaText.image_failed;
                    }
                }
            }
            viewport.addEventListener('pointerdown', event => {
                if (event.button !== 0) return;
                viewport.setPointerCapture?.(event.pointerId);
                const p = point(event);
                pointers.set(event.pointerId, p);
                clearTimeout(viewer.hold);
                if (pointers.size === 1) {
                    gesture = { start: p, initialScale: scale, multiple: false };
                    viewer.hold = setTimeout(() => {
                        if (pointers.size === 1) closeChatViewer();
                    }, 470);
                } else if (pointers.size === 2) {
                    gesture.multiple = true;
                }
            });
            viewport.addEventListener('pointermove', event => {
                const from = pointers.get(event.pointerId);
                if (!from || !gesture) return;
                const to = point(event);
                pointers.set(event.pointerId, to);
                if (distance(to, gesture.start) > 10) clearTimeout(viewer.hold);
                if (pointers.size === 2) {
                    const other = [...pointers.entries()].find(([id]) => id !== event.pointerId)?.[1];
                    const factor = distance(to, other) / Math.max(1, distance(from, other));
                    const nextScale = Math.max(1, Math.min(6, scale * factor));
                    const before = center(from, other), after = center(to, other);
                    x = after.x - (before.x - x) * nextScale / scale;
                    y = after.y - (before.y - y) * nextScale / scale;
                    scale = nextScale;
                    transform();
                } else if (pointers.size === 1 && scale > 1) {
                    x += to.x - from.x;
                    y += to.y - from.y;
                    transform();
                }
            });
            function release(event) {
                clearTimeout(viewer.hold);
                if (!pointers.delete(event.pointerId) || pointers.size || !gesture) return;
                if (event.type === 'pointerup' && !gesture.multiple && gesture.initialScale === 1 && total > 1) {
                    const dx = event.clientX - gesture.start.x, dy = event.clientY - gesture.start.y;
                    if (Math.abs(dx) >= 50 && Math.abs(dx) > 1.3 * Math.abs(dy)) show(viewer.index + (dx < 0 ? 1 : -1));
                }
                gesture = null;
            }
            for (const type of ['pointerup', 'pointercancel', 'lostpointercapture']) viewport.addEventListener(type, release);
            viewport.addEventListener('contextmenu', event => event.preventDefault());
            root.addEventListener('keydown', event => {
                if (event.key === 'Escape') closeChatViewer();
                if (event.key === 'ArrowLeft') show(viewer.index - 1);
                if (event.key === 'ArrowRight') show(viewer.index + 1);
            });
            show(initialIndex);
        }
`;
