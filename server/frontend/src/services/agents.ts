import type { components } from '@/api/schema';
import type { QueryClient } from '@tanstack/react-query';
import { useQueryClient, useMutation, useQuery, type QueryFilters } from '@tanstack/react-query';
import { api, apiData, ApiError } from '@/api/client';
import type { Agent, AgentVersion, SkillVersion } from '@/lib/types';

const listKey = ['agents'] as const;
const versionsKey = (id: string) => ['agent-versions', id] as const;
export function agentChangeQueries(id?: string): QueryFilters[] {
  const list = { queryKey: listKey, exact: true };
  return id ? [list, { queryKey: versionsKey(id), exact: true }] : [list];
}

function invalidateAgent(queryClient: QueryClient, id: string) {
  for (const filter of agentChangeQueries(id)) void queryClient.invalidateQueries(filter);
}

export function useAgents() {
  return useQuery({
    queryKey: listKey,
    queryFn: ({ signal }) => apiData(api.GET('/api/agents', { signal })),
    staleTime: 30_000,
  });
}

export function useAgentVersions(id: string) {
  return useQuery({
    queryKey: versionsKey(id),
    queryFn: ({ signal }) => apiData(api.GET('/api/agents/{id}/versions', { params: { path: { id } }, signal })),
    enabled: !!id,
  });
}

export type AgentRuntime = components['schemas']['AgentRuntime'];

type AgentDraft = {
  id: string;
  name: string;
  description: string;
  manager: AgentRuntime;
  executors: AgentRuntime[];
  instructions: string;
  visibility: Agent['visibility'];
  skillVersionIds: string[];
};

export function useSaveAgent() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async ({ draft, editing, versions }: { draft: AgentDraft; editing: Agent | null; versions?: SkillVersion[] }) => {
      const { id, visibility, skillVersionIds, ...fields } = draft;
      const skills = skillVersionIds.map(versionId => {
        const version = versions?.find(item => item.id === versionId);
        if (version) return { skill_id: version.skill_id, skill_version_id: version.id };
        const previous = editing?.skills?.find(item => item.skill_version_id === versionId);
        if (previous) return previous;
        throw new Error('Unknown skill version');
      });
      const body = { ...fields, name: fields.name.trim(), skills };
      if (editing) {
        return apiData(api.POST('/api/agents/{id}/versions', {
          params: { path: { id: editing.id } }, body: { ...body, base_version_id: editing.current_version_id },
        }));
      }
      return apiData(api.POST('/api/agents', { body: { ...body, id: id.trim(), visibility } }));
    },
    onSuccess: saved => {
      if ('agent_id' in saved) {
        const { id: current_version_id, agent_id, created_at, ...config } = saved;
        queryClient.setQueryData<Agent[]>(listKey, agents => agents?.map(agent =>
          agent.id === agent_id && agent.version < saved.version
            ? { ...agent, ...config, current_version_id, updated_at: created_at } : agent));
        invalidateAgent(queryClient, agent_id);
      } else {
        invalidateAgent(queryClient, saved.id);
      }
    },
    onSettled: (_, error, { editing }) => {
      if (editing && error instanceof ApiError && error.status === 409) invalidateAgent(queryClient, editing.id);
    },
  });
}

export function useUpdateAgentVisibility() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({ id, visibility }: { id: string; visibility: Agent['visibility'] }) =>
      apiData(api.PATCH('/api/agents/{id}/visibility', { params: { path: { id } }, body: { visibility } })),
    onSuccess: (_, { id, visibility }) => {
      queryClient.setQueryData<Agent[]>(listKey, agents => agents?.map(agent => agent.id === id ? { ...agent, visibility } : agent));
      invalidateAgent(queryClient, id);
    },
  });
}

export function conversationAgents(agents: Agent[] | undefined, owner: string | undefined) {
  return (agents ?? []).filter(agent => agent.user_id === owner || agent.visibility === 'workspace');
}

export function useDeleteAgent() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (id: string) => apiData(api.DELETE('/api/agents/{id}', { params: { path: { id } } })),
    onSuccess: (_, id) => invalidateAgent(queryClient, id),
  });
}
