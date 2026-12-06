export const ideCSVCode = String.raw`
function parseCSV(text) {
    const bom = text.startsWith('\uFEFF') ? '\uFEFF' : '';
    text = text.slice(bom.length).replace(/\r\n/g, '\n');
    const rows = [];
    let row = [], cell = '', quoted = false, closed = false;
    for (let index = 0; index < text.length; index++) {
        const character = text[index];
        if (quoted) {
            if (character === '"' && text[index + 1] === '"') {
                cell += '"'; index++;
            } else if (character === '"') {
                quoted = false; closed = true;
            } else cell += character;
        } else if (character === ',' || character === '\n') {
            row.push(cell); cell = ''; closed = false;
            if (character === '\n') { rows.push(row); row = []; }
        } else if (character === '"' && !cell && !closed) {
            quoted = true;
        } else {
            if (closed || character === '"') return null;
            cell += character;
        }
    }
    if (quoted) return null;
    if (cell || row.length || closed) rows.push([...row, cell]);
    return { rows, bom, trailing: text.endsWith('\n') };
}

function encodeCSV(table) {
    return table.bom + table.rows.map(row => row.map(cell =>
        /[",\r\n]/.test(cell) || (!cell && row.length === 1) ? '"' + cell.replace(/"/g, '""') + '"' : cell
    ).join(',')).join('\n') + (table.trailing && table.rows.length ? '\n' : '');
}
`;
