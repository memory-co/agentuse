import { useQuery } from '@tanstack/react-query';
import { getResource } from '@/api/client';
import type { Device } from '@/lib/types';

type Matrix = {
  data: { resultType: 'matrix'; result: { metric: Record<string, string>; values: [number, string][] }[] };
};

export function useDeviceHistory(device: Device, metric: string, hours: number) {
  return useQuery({
    queryKey: ['metrics', device.workspace_id, device.id, metric, hours],
    queryFn: async ({ signal }) => {
      const step = hours * 15;
      const end = Math.floor(Date.now() / 1000);
      const start = end - hours * 3600;
      const avg = (name: string) =>
        `avg_over_time(agentuse_device_${name}{device_id=${JSON.stringify(device.id)}}[${step}s])`;
      const unit = metric === 'cpu' ? 'cores' : 'bytes';
      const query = metric.startsWith('load') ? avg(metric)
        : `100 * ${avg(metric + '_used_' + unit)} / ${avg(metric + '_total_' + unit)}`;
      const params = new URLSearchParams({ query, start: String(start), end: String(end), step: String(step) });
      const { data } = await getResource<Matrix>(`/api/metrics/query_range?${params}`, signal);
      const samples = new Map(data.result[0]?.values ?? []);
      // Keep missing buckets empty across disconnections.
      return Array.from({ length: 241 }, (_, i) => {
        const time = start + i * step;
        return { time, value: Number(samples.get(time)) };
      });
    },
    refetchInterval: device.status === 'online' ? Math.min(60, hours * 15) * 1000 : false,
    retry: 1,
  });
}
