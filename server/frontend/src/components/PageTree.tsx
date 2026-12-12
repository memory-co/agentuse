import { lazy, Suspense } from 'react';
import type { components } from '@/api/schema';
import { Loading } from '@/components/Shared';
import { useLocale } from '@/lib/i18n';

const Chart = lazy(() => import('./PageChart'));
type Node = components['schemas']['PageNode'];

function DataTable({ frame }: { frame: components['schemas']['DataFrame'] }) {
  const fields = frame.fields ?? [];
  return (
    <div className="overflow-auto max-h-96">
      <table className="w-full text-left text-sm">
        <thead className="sticky top-0 bg-background text-muted-foreground">
          <tr>
            {fields.map((field, i) => (
              <th key={i} className="px-2 py-2">
                {field.name}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {fields[0]?.values?.map((_, i) => (
            <tr className="border-t" key={i}>
              {fields.map((f, j) => {
                const v = f.values?.[i];
                return (
                  <td className="whitespace-nowrap px-2 py-2" key={j}>
                    {f.type === 'time' && typeof v === 'number' ? new Date(v).toLocaleString() : String(v ?? '—')}
                  </td>
                );
              })}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

export function PageTree({ node }: { node: Node }) {
  const locale = useLocale();
  const fields = node.frames?.[0]?.fields ?? [];
  const values = fields.find((f) => f.type === 'number')?.values ?? fields[fields.length - 1]?.values ?? [];
  const value = node.value ?? values?.[values.length - 1];
  const title = node.title && (
    <h3 className="mb-3 break-words text-sm font-medium text-muted-foreground">{node.title}</h3>
  );
  switch (node.type) {
    case 'Page':
    case 'Section':
    case 'Card':
    case 'Grid':
    case 'Row': {
      const cols =
        node.type === 'Row' ? Math.max(1, node.children?.length ?? 0) : node.columns || (node.type === 'Grid' ? 12 : 1);
      return (
        <section className={node.type === 'Card' ? 'rounded-xl border bg-background p-4' : ''}>
          {node.title && <h2 className="mb-4 break-words text-lg font-semibold">{node.title}</h2>}
          <div
            className="grid gap-4 @2xl:grid-cols-[var(--columns)]"
            style={{ '--columns': 'repeat(' + cols + ',minmax(0,1fr))' } as React.CSSProperties}
          >
            {node.children?.map((child, i) => (
              <div
                key={i}
                className="min-w-0 @2xl:col-[var(--span)]"
                style={
                  {
                    '--span': 'span ' + Math.min(cols, child.span || (node.type === 'Row' ? 1 : cols)),
                  } as React.CSSProperties
                }
              >
                <PageTree node={child} />
              </div>
            ))}
          </div>
        </section>
      );
    }
    case 'Text':
      return <p className="whitespace-pre-wrap break-words text-sm">{node.value}</p>;
    case 'Stat':
      return (
        <article className="h-full rounded-xl border bg-background p-5">
          {title}
          <div className="break-words text-3xl font-semibold tabular-nums">
            {typeof value === 'number' ? value.toLocaleString(locale) : String(value ?? '—')}
            <span className="ml-1 text-base font-normal text-muted-foreground">{node.unit}</span>
          </div>
        </article>
      );
    case 'Table':
      return (
        <article className="rounded-xl border bg-background p-4">
          {title}
          {node.frames?.map((f, i) => (
            <DataTable frame={f} key={i} />
          ))}
        </article>
      );
    case 'BarChart':
    case 'TimeSeries':
    case 'PieChart':
    case 'Gauge':
      return (
        <article className="rounded-xl border bg-background p-4">
          {title}
          {!node.frames?.length && !node.value ? (
            <p className="py-16 text-center text-sm text-muted-foreground">
              {locale === 'zh' ? '所选时间范围内暂无数据' : 'No data in this time range'}
            </p>
          ) : (
            <Suspense fallback={<Loading />}>
              <Chart node={node} />
            </Suspense>
          )}
        </article>
      );
    default:
      return null;
  }
}
