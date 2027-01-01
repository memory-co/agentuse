import { cn } from '@/lib/utils';

type Props<T extends string> = {
  label: string;
  options: readonly { value: T; label: string }[];
  value: T;
  onChange: (value: T) => void;
};

export function SegmentedControl<T extends string>({ label, options, value, onChange }: Props<T>) {
  return <div role="group" aria-label={label} className="inline-flex max-w-full shrink-0 gap-0.5 rounded-lg bg-muted p-1">
    {options.map(option => <button key={option.value} type="button" aria-pressed={option.value === value}
      onClick={() => onChange(option.value)} title={option.label}
      className={cn('max-w-24 truncate rounded-md px-3 py-1.5 leading-5 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring sm:max-w-40',
        option.value === value ? 'bg-card text-foreground shadow-xs ring-1 ring-border' : 'text-muted-foreground hover:text-foreground')}>
      {option.label}
    </button>)}
  </div>;
}
