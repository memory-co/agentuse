import { useQueryClient } from '@tanstack/react-query';
import { workspaceAPIPath, currentWorkspaceID } from '@/lib/workspace';
import { useEffect } from 'react';
import { getActAs, useActAs } from '@/lib/actas';
import { createBrowserQueryRefresh, type BrowserNotice } from '@/services/browser-notifications';
import { verifyBrowserSession } from '@/services/session';
import { refreshWorkspaces } from '@/services/workspaces';

// One notification socket per authenticated application. HTTP remains the data
// source; ready always reconciles active queries, including after a disconnect.
export function useBrowserNotifications(userID: string, workspace: string) {
  const actingAs = useActAs();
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
      if (actingAs) url.searchParams.set('as', actingAs);
      const current = new WebSocket(url);
      const stillCurrent = () => !stopped && socket === current && currentWorkspaceID() === workspace && getActAs() === actingAs;
      const refresh = createBrowserQueryRefresh(queryClient, stillCurrent);
      socket = current;
      current.onmessage = event => {
        if (!stillCurrent()) return;
        try {
          const notice = JSON.parse(event.data) as BrowserNotice;
          if (notice.type === 'ready') {
            delay = 1000;
            refresh([{ resource: 'reset' }]);
          } else if (notice.type === 'changed' && Array.isArray(notice.changes)) {
            refresh(notice.changes);
          }
        } catch { /* Ignore malformed notifications; reconnect reconciles state. */ }
      };
      current.onclose = () => {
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
    return () => { stopped = true; if (retry) clearTimeout(retry); socket?.close(); };
  }, [userID, workspace, actingAs, queryClient]);
}
