import catalog from './assets/ui_text_mobile.csv';

export function uiText(id, values = {}) {
  if (!Object.hasOwn(catalog.en, id)) throw new Error(`Missing UI text ID: ${id}`);
  return catalog.en[id].replace(/\{(\w+)\}/g, (placeholder, key) => (
    Object.hasOwn(values, key) ? String(values[key]) : placeholder
  ));
}

export function htmlText(id, values) {
  const escapes = { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' };
  return uiText(id, values).replace(/[&<>"']/g, character => escapes[character]);
}

export function scriptText(id) {
  return JSON.stringify(uiText(id)).replace(/</g, '\\u003c');
}
