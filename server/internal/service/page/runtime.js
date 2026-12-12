// Runs in a fresh VM per document. Only plain, serializable chart data and
// component properties cross back to Go.
for (const key of [
  'std',
  'os',
  'bjson',
  'loadScript',
  'print',
  'console',
  'setTimeout',
  'setInterval',
  'clearTimeout',
  'clearInterval',
]) {
  delete globalThis[key];
}
// Close dynamic code entry points as well as static module imports.
for (const fn of [function () {}, async function () {}, function* () {}, async function* () {}]) {
  Object.defineProperty(Object.getPrototypeOf(fn), 'constructor', {
    value: undefined,
    writable: false,
    configurable: false,
  });
}
delete globalThis.eval;
delete globalThis.Function;
const jsx = (type, props) => ({ type, props: props || {} });
const Fragment = Symbol('Fragment');
const react = {
  Fragment,
  jsx,
  jsxs: jsx,
  createElement(type, props, ...children) {
    return jsx(type, children.length ? { ...props, children } : props);
  },
};
const ui = { usePageProps: () => input.params };
for (const name of [
  'Page',
  'Grid',
  'Row',
  'Section',
  'Card',
  'Stat',
  'TimeSeries',
  'BarChart',
  'PieChart',
  'Gauge',
  'Table',
  'Text',
  'PageEmbed',
  'Query',
])
  ui[name] = name;

function frames(datasource, query, range, params) {
  const reply = JSON.parse(__query(JSON.stringify({ datasource, query, params, range })));
  if (reply.error) throw Error(reply.error);
  return reply.frames;
}
async function query(datasource, expr, options = {}) {
  const data = frames(datasource, expr, !!options.range, options.params || input.params);
  return data.flatMap((frame) =>
    (frame.fields[0]?.values || []).map((_, index) =>
      Object.fromEntries([
        ['name', frame.name],
        ...Object.entries(frame.labels || {}),
        ...frame.fields.map((f) => [f.name, f.values[index]]),
      ]),
    ),
  );
}
function require(name) {
  switch (name) {
    case 'react':
    case 'react/jsx-runtime':
      return react;
    case '@agentuse/ui':
      return ui;
    case '@agentuse/data':
      return { query, timeRange: { from: input.from, to: input.to } };
    default:
      throw Error('Unavailable module');
  }
}
let count = 0;
async function walk(node, ds, depth) {
  if (++count > 1500 || depth > 40) throw Error('Page too complex');
  node = await node;
  if (node == null || typeof node === 'boolean') return [];
  if (Array.isArray(node)) {
    const out = [];
    for (const child of node) out.push(...(await walk(child, ds, depth + 1)));
    return out;
  }
  if (typeof node !== 'object') return [{ type: 'Text', value: String(node) }];
  const { type, props: p } = node;
  if (typeof type === 'function') return walk(type(p), ds, depth + 1);
  if (type === Fragment) return walk(p.children, ds, depth + 1);
  const datasource = p.datasource || ds;
  const out = {
    type,
    title: p.title,
    unit: p.unit,
    span: p.span,
    columns: p.columns,
    height: p.height === 'auto' ? undefined : p.height,
  };
  if (type === 'PageEmbed') return [{ ...out, name: p.name, params: p.params, version: p.version }];
  if (type === 'Text' || p.value != null) out.value = String(p.value ?? p.children ?? '');
  const range = type === 'TimeSeries';
  if (p.query) out.frames = frames(datasource, p.query, range, p.params || input.params);
  if (p.data != null) {
    const rows = p.data.map((r, i) => (typeof r === 'object' && r ? r : { index: String(i), value: r }));
    out.frames = [
      {
        name: p.title || '',
        fields: Object.keys(rows[0] || {}).map((name) => ({
          name,
          type: name === 'time' ? 'time' : typeof (rows.find((row) => row[name] != null)?.[name] ?? ''),
          values: rows.map((row) => row[name]),
        })),
      },
    ];
  }
  if (type !== 'Text' && p.children != null) {
    out.children = [];
    for (const child of [p.children].flat(Infinity)) {
      if (child?.type === 'Query') {
        const q = child.props;
        const list = frames(q.datasource || datasource, q.expr || q.sql || q.query, range, q.params || input.params);
        for (const frame of list) {
          if (q.legend || q.refId) frame.name = q.legend || q.refId;
          (out.frames ||= []).push(frame);
        }
      } else out.children.push(...(await walk(child, datasource, depth + 1)));
    }
  }
  return [out];
}
let result;
function mount(root) {
  result = (async () => {
    const items = await walk(typeof root === 'function' ? root(input.params) : root, 'agentuse', 0);
    return JSON.stringify(items.length === 1 ? items[0] : { type: 'Page', children: items });
  })();
}
