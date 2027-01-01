import { workspaceHref } from '@/lib/workspace';

const docs = new URL('https://github.com/memory-co/agentuse/blob/main/docs/');
const routes = new Map([
  ['platform/agentuse/readme.md', '/settings/design/architecture'],
  ['platform/infractl/readme.md', '/settings/design/infractl'],
  ['platform/providerService/readme.md', '/settings/design/provider'],
  ['platform/cloudNativeControlPlane/readme.md', '/settings/design/control-plane'],
  ['platform/permissionService/readme.md', '/settings/design/permission'],
  ['platform/routerService/readme.md', '/settings/design/router'],
  ['platform/viewService/readme.md', '/settings/design/view'],
  ['platform/conversationService/readme.md', '/settings/design/conversation'],
  ['platform/channelService/readme.md', '/settings/design/channel'],
  ['platform/decisionService/readme.md', '/settings/design/decision'],
  ['platform/inboxService/readme.md', '/settings/design/inbox'],
  ['platform/itemService/readme.md', '/settings/design/item'],
  ['platform/fileService/readme.md', '/settings/design/file'],
  ['platform/assetService/readme.md', '/settings/design/asset'],
  ['platform/runService/readme.md', '/settings/design/run'],
  ['platform/pageService/readme.md', '/settings/design/page'],
  ['platform/metricService/readme.md', '/settings/design/metric'],
  ['platform/clientService/readme.md', '/settings/design/client'],
  ['platform/operationService/readme.md', '/settings/design/operation'],
  ['platform/nodeService/readme.md', '/settings/design/node'],
  ['platform/ingressService/readme.md', '/settings/design/ingress'],
  ['platform/harnessService/readme.md', '/settings/design/harness'],
  ['platform/harnessctl/readme.md', '/settings/design/harnessctl'],
  ['platform/agentuse-proxy/readme.md', '/settings/design/proxy'],
  ['platform/workspaceService/readme.md', '/settings/design/workspace'],
  ['platform/userService/readme.md', '/settings/design/user'],
  ['platform/settingService/readme.md', '/settings/design/setting'],
  ['platform/agentService/readme.md', '/settings/design/agent'],
  ['server/devices/schema/readme.md', '/node/help/schema'],
  ['server/harnessctl/use/readme.md', '/settings/harnesses/help/use'],
  ['server/harnessctl/claude-code/readme.md', '/settings/harnesses/help/claude-code'],
  ['server/assets/use/readme.md', '/assets/help/use'],
  ['server/issues/use/readme.md', '/items/help/use'],
  ['server/explorer/use/readme.md', '/explorer/help/use'],
  ['server/explorer/api/readme.md', '/explorer/help/api'],
  ['server/explorer/schema/readme.md', '/explorer/help/schema'],
  ['server/explorer/faq/readme.md', '/explorer/help/faq'],
]);

// Resolve repository-relative links from bundled docs. The same Markdown links
// remain browsable as files on GitHub.
export function documentLink(source: string, href: string) {
  if (/^(?:[a-z][a-z\d+.-]*:|\/|#|\?)/i.test(href)) return;
  const target = new URL(href, new URL(source, docs));
  if (target.href.startsWith(docs.href) && !target.hash && !target.search) {
    const document = target.pathname.slice(docs.pathname.length).replace(/\.en\.md$/, '.md');
    const route = routes.get(document);
    if (route) return { href: workspaceHref(route), target: '_self' };
    if (document === 'server/api.md') return { href: '/api/docs' };
  }
  return { href: target.href };
}
