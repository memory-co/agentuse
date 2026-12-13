import { bindVoice, unbindVoice, voiceNotice } from '@/services/voice';
import { useQueryClient } from '@tanstack/react-query';
import { workspaceAPIPath, currentWorkspaceID } from '@/lib/workspace';
import { useEffect } from 'react';
import { createBrowserQueryRefresh, type BrowserNotice } from '@/services/browser-notifications';
import { verifyBrowserSession } from '@/services/session';
import { refreshWorkspaces } from '@/services/workspaces';

// One notification socket per authenticated application. HTTP remains the data
// source; ready always reconciles active queries, including after a disconnect.
export function useBrowserNotifications(userID: string, workspace: string) {
  const queryClient = useQueryClient();
  useEffect(() => {
    let stopped = false;
    let socket: WebSocket | undefined;
    let retry: ReturnType<typeof setTimeout> | undefined;
    let delay = 1000;
    const connect = () => {
      if (stopped) return;
      const url = new URL(workspaceAPIPath('/api/browser/ws', workspace), location.href);
      url.protocol = location.protocol === 'https:' ? 'wss:' : 'ws:';
      const current = new WebSocket(url);
      const stillCurrent = () => !stopped && socket === current && currentWorkspaceID() === workspace;
      const refresh = createBrowserQueryRefresh(queryClient, stillCurrent);
      socket = current;
      current.onmessage = event => {
        if (!stillCurrent()) return;
        try {
          const notice = JSON.parse(event.data) as BrowserNotice;
          if (notice.type === 'ready') {
            bindVoice(current);
            delay = 1000;
            void refreshWorkspaces();
            refresh([{ resource: 'reset' }]);
          } else if (notice.type.startsWith('voice.')) {
            voiceNotice(notice);
          } else if (notice.type === 'changed' && Array.isArray(notice.changes)) {
            if (notice.changes.some(change => change.resource === 'workspaces')) void refreshWorkspaces();
            for (const change of notice.changes) {
              if (change.resource === 'devices' || change.resource === 'reset') {
                voiceNotice({ type: 'route-changed', device_id: change.id });
              }
            }
            refresh(notice.changes);
          }
        } catch { /* Ignore malformed notifications; reconnect reconciles state. */ }
      };
      current.onclose = () => {
        unbindVoice(current);
        if (!stillCurrent()) return;
        // Browser WebSocket APIs hide failed handshake status codes. Verify the
        // cookie through HTTP so expired login returns to the login page.
        verifyBrowserSession(stillCurrent);
        void refreshWorkspaces();
        retry = setTimeout(connect, delay + Math.random() * 250);
        delay = Math.min(delay * 2, 30000);
      };
    };
    connect();
    return () => { stopped = true; unbindVoice(socket); if (retry) clearTimeout(retry); socket?.close(); };
  }, [userID, workspace, queryClient]);
}
