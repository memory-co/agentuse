import type { QueryClient } from '@tanstack/react-query';
import { useQueryClient, useMutation, useQuery } from '@tanstack/react-query';
import { api, apiData } from '@/api/client';
import type { components } from '@/api/schema';
import type { ViewFilters } from '@/services/views';
import type { Device } from '@/lib/types';

const listKey = ['devices'] as const;
export const deviceChangeQuery = { queryKey: listKey };
const refresh = (queryClient: QueryClient) => queryClient.invalidateQueries(deviceChangeQuery);

export const canUpgradeDevice = (device: Device) => device.status === 'online' && device.capabilities.includes('client-upgrade-v1');
export const isDeviceUpgrading = (device: Device) => device.client_upgrade?.status === 'downloading' || device.client_upgrade?.status === 'restarting';

export function useDevices(watchUpgrades = false, filters: ViewFilters = [], enabled = true) {
  return useQuery({
    queryKey: filters.length ? [...listKey, 'list', filters] : listKey,
    queryFn: async ({ signal }) => (await apiData(api.GET('/api/devices', {
      signal, params: { query: { filters: filters.length ? JSON.stringify(filters) : undefined } },
    }))).map(deviceInfo),
    enabled,
    refetchInterval: query => watchUpgrades && query.state.data?.some(isDeviceUpgrading) ? 2000 : false,
  });
}

export function useDevice(id: string, placeholderData?: Device) {
  return useQuery({
    queryKey: [...listKey, 'detail', id],
    queryFn: async ({ signal }) => deviceInfo(await apiData(api.GET('/api/devices/{id}', { signal, params: { path: { id } } }))),
    placeholderData, enabled: !!id,
    refetchInterval: query => query.state.data && isDeviceUpgrading(query.state.data) ? 2000 : false,
  });
}

export function useClientRelease(enabled: boolean) {
  return useQuery({
    queryKey: ['client-release'],
    queryFn: ({ signal }) => apiData(api.GET('/api/devices/latest-release', { signal })),
    enabled,
    staleTime: 5 * 60_000,
    refetchInterval: 5 * 60_000,
  });
}

type DeviceDTO = components['schemas']['Device'];
type ReceiveSetupCommand = (id: string, command: string) => void;

function deviceInfo(dto: DeviceDTO): Device {
  const { setup_command: _command, setup_token: _token, setup_server_pin: _pin, ...device } = dto;
  return { ...device, capabilities: device.capabilities ?? [], harnesses: device.harnesses ?? [] };
}

async function publishDeviceSetup(queryClient: QueryClient, device: DeviceDTO, receiveCommand: ReceiveSetupCommand) {
  const command = device.setup_command;
  const listed = deviceInfo(device);
  // Store the pending device first, then hand the command to its page.
  // Both mutations return void so their result cache holds no credentials.
  await queryClient.cancelQueries(deviceChangeQuery);
  queryClient.setQueryData<Device[]>(listKey, current => current?.some(item => item.id === listed.id)
    ? current.map(item => item.id === listed.id ? listed : item)
    : [...(current ?? []), listed]);
  queryClient.setQueryData([...listKey, 'detail', listed.id], listed);
  if (command) receiveCommand(listed.id, command);
}

export function useCreateDevice(receiveCommand: ReceiveSetupCommand) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async ({ name, visibility }: { name: string; visibility: Device['visibility'] }) => {
      const device = await apiData(api.POST('/api/devices', { body: { name: name.trim(), visibility } }));
      await publishDeviceSetup(queryClient, device, receiveCommand);
    },
    onSuccess: () => { void refresh(queryClient); },
  });
}

export function useUpdateDeviceVisibility(id: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (visibility: Device['visibility']) =>
      apiData(api.PATCH('/api/devices/{id}/visibility', { params: { path: { id } }, body: { visibility } })),
    onSuccess: () => refresh(queryClient),
  });
}

export function useResetDevice(id: string, receiveCommand: ReceiveSetupCommand) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async () => {
      const device = await apiData(api.POST('/api/devices/{id}/reset', { params: { path: { id } } }));
      await publishDeviceSetup(queryClient, device, receiveCommand);
    },
    onSuccess: () => refresh(queryClient),
  });
}

export function useDeleteDevice(id: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: () => apiData(api.DELETE('/api/devices/{id}', { params: { path: { id } } })),
    onSuccess: () => { void refresh(queryClient); },
  });
}

export function useUpgradeDevice(id: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: () => apiData(api.POST('/api/devices/{id}/upgrade', { params: { path: { id } } })),
    onSuccess: () => refresh(queryClient),
  });
}

export function useSetDeviceHarness(id: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({ harness, enabled }: { harness: string; enabled: boolean }) =>
      apiData(api.PUT('/api/devices/{id}/harnesses/{harness}', { params: { path: { id, harness } }, body: { enabled } })),
    onSuccess: () => { void refresh(queryClient); },
  });
}
