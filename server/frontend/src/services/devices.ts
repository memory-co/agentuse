import type { Grant } from './permissions';
import type { QueryClient } from '@tanstack/react-query';
import { useQueryClient, useMutation, useQuery } from '@tanstack/react-query';
import { api, apiData } from '@/api/client';
import type { components } from '@/api/schema';
import type { ViewFilters } from '@/services/views';
import { useWorkspaceID } from '@/lib/workspace';
import type { Device } from '@/lib/types';

const listKey = ['devices'] as const;
export const deviceChangeQuery = { queryKey: listKey };
const refresh = (queryClient: QueryClient) => queryClient.invalidateQueries(deviceChangeQuery);

export const canUpgradeDevice = (device: Device) => device.status === 'online' && device.capabilities.includes('client-upgrade-v1');
export const isDeviceUpgrading = (device: Device) => device.client_upgrade?.status === 'downloading' || device.client_upgrade?.status === 'restarting';

export function useDevices(watchStatus = false, filters: ViewFilters = [], enabled = true) {
  return useQuery({
    queryKey: filters.length ? [...listKey, 'list', filters] : listKey,
    queryFn: async ({ signal }) => {
      const devices = await apiData(api.GET('/api/devices', {
        params: { query: { filters: filters.length ? JSON.stringify(filters) : undefined } }, signal,
      }));
      return devices.map(deviceInfo);
    },
    enabled,
    refetchInterval: ({ state: { data } }) => {
      if (!watchStatus || !data) return false;
      if (data.some(isDeviceUpgrading)) return 2000;
      return data.some(d => d.status === 'online') ? 10000 : false;
    },
  });
}

export function useRuntimeDevices() {
  return useQuery({
    queryKey: [...listKey, 'runtimes'],
    queryFn: ({ signal }) => apiData(api.GET('/api/devices/runtimes', { signal })),
  });
}

export function useRuntimeModels(userID: string, id: string, harness: string, enabled: boolean) {
  const workspace = useWorkspaceID();
  return useQuery({
    queryKey: [...listKey, 'models', workspace, userID, id, harness],
    queryFn: ({ signal }) => apiData(api.GET('/api/devices/{id}/harnesses/{harness}/models', {
      params: { path: { id, harness } }, signal,
    })),
    enabled: enabled && !!id && !!harness,
    staleTime: 60_000,
    refetchOnWindowFocus: false,
  });
}

export function useDevice(id: string, placeholderData?: Device) {
  return useQuery({
    queryKey: [...listKey, 'detail', id],
    queryFn: async ({ signal }) => deviceInfo(await apiData(api.GET('/api/devices/{id}', { params: { path: { id } }, signal }))),
    placeholderData, enabled: !!id,
    refetchInterval: ({ state: { data } }) => data && isDeviceUpgrading(data) ? 2000 : data?.status === 'online' ? 10000 : false,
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
    mutationFn: async ({ name, access }: { name: string; access: Grant[] }) => {
      const device = await apiData(api.POST('/api/devices', { body: { name: name.trim(), access } }));
      await publishDeviceSetup(queryClient, device, receiveCommand);
    },
    onSuccess: () => { void refresh(queryClient); },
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

export function useSetDeviceHarnessScope(id: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({ harness, scope }: { harness: string; scope: components['schemas']['DeviceHarness']['scope'] }) =>
      apiData(api.PUT('/api/devices/{id}/harnesses/{harness}', { params: { path: { id, harness } }, body: { scope } })),
    onSuccess: device => {
      queryClient.setQueryData([...listKey, 'detail', id], deviceInfo(device));
      return refresh(queryClient);
    },
  });
}

export type DevicePort = components['schemas']['DevicePort'];
type PortSettings = components['schemas']['DevicePortRequest'];
const portsKey = (id: string) => [...listKey, 'detail', id, 'ports'] as const;

export function useDevicePorts(id: string) {
  return useQuery({
    queryKey: portsKey(id),
    queryFn: ({ signal }) => !id
      ? apiData(api.GET('/api/deviceports', { signal }))
      : apiData(api.GET('/api/devices/{id}/ports', { signal, params: { path: { id } } })),
    refetchInterval: ({ state: { data } }) => data?.available && data.ports?.some(p => p.enabled) ? 4000 : false,
  });
}

type PortChange = { portID?: string; body: PortSettings } | { portID: string; body?: never };

export function useChangeDevicePort(id: string) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: async ({ portID, body }: PortChange) => {
      if (!body) {
        await apiData(api.DELETE('/api/devices/{id}/ports/{port_id}', { params: { path: { id, port_id: portID } } }));
      } else if (portID) {
        await apiData(api.PUT('/api/devices/{id}/ports/{port_id}', { params: { path: { id, port_id: portID } }, body }));
      } else {
        await apiData(api.POST('/api/devices/{id}/ports', { params: { path: { id } }, body }));
      }
    },
    onSuccess: () => client.invalidateQueries(deviceChangeQuery),
  });
}

export function usePortHistory(id: string, enabled: boolean) {
  return useQuery({
    queryKey: [...portsKey(id), 'history'],
    enabled,
    queryFn: ({ signal }) => apiData(api.GET('/api/devices/{id}/ports/history', { signal, params: { path: { id } } })),
    refetchInterval: 10000,
  });
}
