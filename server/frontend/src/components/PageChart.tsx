import { useEffect, useRef } from 'react';
import { init, use } from 'echarts/core';
import { BarChart, GaugeChart, LineChart, PieChart } from 'echarts/charts';
import { DataZoomComponent, GridComponent, LegendComponent, TooltipComponent } from 'echarts/components';
import { CanvasRenderer } from 'echarts/renderers';
import type { components } from '@/api/schema';

use([
  BarChart,
  GaugeChart,
  LineChart,
  PieChart,
  DataZoomComponent,
  GridComponent,
  LegendComponent,
  TooltipComponent,
  CanvasRenderer,
]);

export default function PageChart({ node }: { node: components['schemas']['PageNode'] }) {
  const host = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (!host.current) return;
    const chart = init(host.current);
    const lines = (node.frames ?? []).flatMap((frame) => {
      const fields = frame.fields ?? [];
      const axis = fields.find((field) => field.type === 'time' || field.type === 'string');
      return fields
        .filter((f) => f.type === 'number')
        .map((f) => ({
          name: f.name === 'value' && frame.name ? frame.name : f.name,
          axis,
          data: (f.values ?? []).map((v, i) => [axis?.values?.[i] ?? i, v]),
        }));
    });
    const gauge = node.type === 'Gauge';
    const pie = node.type === 'PieChart';
    const bar = node.type === 'BarChart';
    const time = lines[0]?.axis?.type === 'time';
    const numeric =
      pie && lines.length === 1 && lines[0].axis?.type === 'string'
        ? lines[0].data.map(([key, value]) => ({ name: String(key), value }))
        : lines.map((line) => ({ name: line.name, value: line.data[line.data.length - 1]?.[1] }));
    const { color, fontSize, fontFamily, fontWeight } = getComputedStyle(host.current);
    const font = { fontSize: parseFloat(fontSize), fontFamily, fontWeight: Number(fontWeight) };
    const textStyle = { color, ...font };
    chart.setOption({
      animation: false,
      color: ['#2563eb', '#059669', '#d97706', '#9333ea', '#0891b2', '#e11d48'],
      textStyle,
      tooltip: { trigger: pie || gauge ? 'item' : 'axis', renderMode: 'richText', confine: true, textStyle: font },
      legend: { show: !gauge, type: 'scroll', bottom: 0, textStyle },
      ...(!pie &&
        !gauge && {
          grid: { top: 18, left: 12, right: 20, bottom: 38, containLabel: true },
          xAxis: {
            type: time ? 'time' : 'category',
            axisLabel: { ...textStyle, hideOverlap: true },
            splitNumber: host.current.clientWidth < 500 ? 3 : 6,
          },
          yAxis: { type: 'value', axisLabel: textStyle, splitLine: { lineStyle: { color: '#94a3b830' } } },
          dataZoom: [{ type: 'inside', zoomOnMouseWheel: 'ctrl' }],
        }),
      series: gauge
        ? [
            {
              type: 'gauge',
              data: [{ value: Number(node.value ?? numeric[0]?.value ?? 0) }],
              axisLabel: textStyle,
              detail: textStyle,
            },
          ]
        : pie
          ? [{ type: 'pie', radius: ['40%', '68%'], center: ['50%', '44%'], label: textStyle, data: numeric }]
          : lines.map(({ name, data }) => ({ name, data, type: bar ? 'bar' : 'line', showSymbol: data.length < 3 })),
    });
    const observer = new ResizeObserver(() => chart.resize());
    observer.observe(host.current);
    return () => {
      observer.disconnect();
      chart.dispose();
    };
  }, [node]);
  return (
    <div
      ref={host}
      role="img"
      aria-label={node.title || node.type}
      style={{ height: Math.max(160, (node.height || 300) - 50) }}
    />
  );
}
