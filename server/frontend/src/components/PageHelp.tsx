import { CircleHelp, type LucideIcon } from 'lucide-react';
import { Markdown } from '@/components/Markdown';
import { Button } from '@/components/ui/button';
import { Dialog, DialogContent, DialogHeader, DialogTitle, DialogTrigger } from '@/components/ui/dialog';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { useT } from '@/lib/i18n';

export type HelpTopic = {
  id: string;
  icon: LucideIcon;
  title: string;
  summary: string;
  body: string;
};

export function PageHelp({ page, topics }: { page: string; topics: readonly [HelpTopic, ...HelpTopic[]] }) {
  const t = useT();
  const title = t('help.title', { page });
  return <Dialog>
    <DialogTrigger render={<Button variant="ghost" size="sm" className="ml-auto shrink-0 text-muted-foreground" aria-label={title} />}>
      <CircleHelp />{t('help.label')}
    </DialogTrigger>
    <DialogContent className="flex h-[min(46rem,calc(100dvh-2rem))] flex-col gap-3 overflow-hidden p-3 sm:max-w-5xl sm:gap-4 sm:p-5">
      <DialogHeader className="shrink-0 pr-8">
        <DialogTitle className="leading-7 font-semibold">{title}</DialogTitle>
      </DialogHeader>
      <Tabs defaultValue={topics[0].id} className="min-h-0 flex-1 gap-3 sm:gap-4">
        <TabsList aria-label={t('help.topics')} className="grid w-full shrink-0 auto-cols-fr grid-cols-2 gap-2 bg-transparent p-0 group-data-horizontal/tabs:h-auto md:grid-flow-col md:grid-cols-none">
          {topics.map(({ id, icon: Icon, title, summary }) => <TabsTrigger key={id} value={id}
            className="h-full min-w-0 flex-col items-start justify-start gap-1 rounded-lg border-border bg-panel px-3 py-2 text-left whitespace-normal text-foreground hover:border-input data-active:border-ring data-active:bg-muted sm:gap-1.5 sm:p-3">
            <span className="flex items-center gap-2 font-semibold"><Icon className="size-4 text-muted-foreground" />{title}</span>
            <span className="hidden text-xs leading-relaxed font-normal text-muted-foreground sm:block">{summary}</span>
          </TabsTrigger>)}
        </TabsList>
        {topics.map(topic => <TabsContent key={topic.id} value={topic.id}
          className="min-h-0 overflow-auto rounded-lg border bg-background focus-visible:ring-2 focus-visible:ring-ring/50">
          <Markdown className="mx-auto max-w-3xl px-4 py-4 sm:px-8 sm:py-6">{topic.body}</Markdown>
        </TabsContent>)}
      </Tabs>
    </DialogContent>
  </Dialog>;
}
