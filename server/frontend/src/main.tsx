import React from 'react';
import ReactDOM from 'react-dom/client';
import { QueryClientProvider } from '@tanstack/react-query';
import { TooltipProvider } from '@/components/ui/tooltip';
import { Toaster } from '@/components/ui/sonner';
import { queryClient } from '@/lib/query';
import { initializeNavigation } from '@/lib/workspace';
import { takeLoginActivation } from '@/services/session';
import { App } from '@/App';
import './index.css';

// 跟随系统深浅色。
const dark = window.matchMedia('(prefers-color-scheme: dark)');
const applyTheme = () => document.documentElement.classList.toggle('dark', dark.matches);
applyTheme();
dark.addEventListener('change', applyTheme);
const activation = takeLoginActivation();
initializeNavigation();

ReactDOM.createRoot(document.getElementById('root')!).render(
  <React.StrictMode>
    <QueryClientProvider client={queryClient}>
      <TooltipProvider delay={0}><App initialActivation={activation} /></TooltipProvider>
      <Toaster position="bottom-center" />
    </QueryClientProvider>
  </React.StrictMode>,
);
