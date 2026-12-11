import { strict as assert } from 'node:assert';
import { readFileSync, writeFileSync } from 'node:fs';
import { createRequire } from 'node:module';
import { dirname, join } from 'node:path';
import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';

const require = createRequire(import.meta.url);
const root = dirname(require.resolve('lucide-react/package.json'));
const { icons } = require('lucide-react');
const index = readFileSync(join(root, 'dist/esm/icons/index.js'), 'utf8');
const entries = [...index.matchAll(/export \{ default as (\w+) \} from '\.\/([a-z0-9-]+)\.js';/g)]
  .map(([, key, name]) => ({ key, name }))
  .sort((a, b) => a.name < b.name ? -1 : a.name > b.name ? 1 : 0);
assert.equal(entries.length, Object.keys(icons).length, 'Lucide icon index does not match the public catalog');
assert.equal(new Set(entries.map(({ name }) => name)).size, entries.length, 'Duplicate Lucide icon names');

const symbols = entries.map(({ key, name }) => {
  assert(icons[key], `Missing icon ${key}`);
  const svg = renderToStaticMarkup(createElement(icons[key]));
  const match = svg.match(/^<svg [^>]*viewBox="0 0 24 24"[^>]*>(.*)<\/svg>$/s);
  assert(match, `Unexpected SVG for ${name}`);
  return `<symbol id="${name}" viewBox="0 0 24 24">${match[1]}</symbol>`;
});
const license = readFileSync(join(root, 'LICENSE'), 'utf8').trim();
const files = [
  ['../../../internal/workspace/item_icons.txt', entries.map(({ name }) => name).join('\n') + '\n'],
  ['../src/lib/item-icons.svg', `<svg xmlns="http://www.w3.org/2000/svg">\n<!-- Generated from lucide-react.\n${license}\n-->\n${symbols.join('\n')}\n</svg>\n`],
];
for (const [relative, content] of files) {
  const path = new URL(relative, import.meta.url);
  if (process.argv.includes('--check')) {
    assert.equal(readFileSync(path, 'utf8') === content, true, `Regenerate ${relative} with npm run icons:generate`);
  } else {
    writeFileSync(path, content);
  }
}
