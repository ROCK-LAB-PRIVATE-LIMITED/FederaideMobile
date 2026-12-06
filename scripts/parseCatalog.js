// Catalogs use quoted cells and can contain commas, escaped quotes, and newlines.
function parseCatalog(source) {
  const lines = source.replace(/^\uFEFF/, '').replace(/\r\n/g, '\n');
  const rows = [];
  let row = [];
  let offset = 0;

  while (offset < lines.length) {
    const field = /(?:"((?:[^"]|"")*)"|([^",\n]*))([,\n]|$)/y;
    field.lastIndex = offset;
    const match = field.exec(lines);
    if (!match) throw new Error(`Invalid catalog CSV at character ${offset}`);
    const [, quoted, bare, separator] = match;
    row.push(quoted === undefined ? bare : quoted.replace(/""/g, '"'));
    offset = field.lastIndex;
    if (separator !== ',') {
      if (row.length !== 1 || row[0] !== '') rows.push(row);
      row = [];
    }
  }

  const [header, ...messages] = rows;
  if (!header || header[0] !== 'id' || !header.includes('en')) {
    throw new Error('Catalog requires id and en columns');
  }
  const languages = header.slice(1);
  const catalog = Object.fromEntries(languages.map(language => [language, Object.create(null)]));
  for (const [id, ...translations] of messages) {
    if (!id || translations.length !== languages.length || Object.hasOwn(catalog.en, id)) {
      throw new Error(`Invalid or duplicate catalog ID: ${id}`);
    }
    languages.forEach((language, index) => { catalog[language][id] = translations[index]; });
  }
  return catalog;
}

module.exports = { parseCatalog };
