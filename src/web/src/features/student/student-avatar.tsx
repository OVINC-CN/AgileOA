import { UserRound } from 'lucide-react';
import { Popover } from 'radix-ui';
import { useState } from 'react';

import { Button } from '@/components/ui/button';
import { LoadingIcon } from '@/components/ui/loading-icon';
import { emptyValueLabel } from '@/lib/format';
import { useLoadingDelay } from '@/lib/loading';
import { cn } from '@/lib/utils';

const avatarPreviewLongEdge = 196;

interface AvatarSize {
  width: number;
  height: number;
}

export function StudentAvatar({
  name,
  src,
  loading = false,
  compact = false,
}: {
  name: string;
  src: string;
  loading?: boolean;
  compact?: boolean;
}) {
  return <AvatarImage key={src} name={name} src={src} loading={loading} compact={compact} />;
}

function AvatarImage({
  name,
  src,
  loading,
  compact,
}: {
  name: string;
  src: string;
  loading: boolean;
  compact: boolean;
}) {
  const [status, setStatus] = useState<'loading' | 'failed' | AvatarSize>('loading');
  const pending = useLoadingDelay(loading || (src !== '' && status === 'loading'));
  const frame = cn(
    'glass-panel flex shrink-0 items-center justify-center rounded-lg border',
    compact ? 'size-8' : 'size-20',
  );
  const spinner = (
    <LoadingIcon className={cn('text-muted-foreground', compact ? 'size-4' : 'size-6')} />
  );
  if (!src || status === 'failed') {
    return (
      <span
        className={frame}
        role={pending ? 'status' : undefined}
        aria-label={pending ? '正在加载头像' : compact ? undefined : `${name}暂无头像`}
        aria-hidden={compact && !pending ? true : undefined}
        aria-busy={pending}
      >
        {pending ? (
          spinner
        ) : compact ? (
          <span className="text-muted-foreground">
            {Array.from(name.trim())[0] ?? emptyValueLabel}
          </span>
        ) : (
          <UserRound className="size-8 text-muted-foreground" aria-hidden="true" />
        )}
      </span>
    );
  }

  const alt = `${name}的头像`;
  return (
    <Popover.Root>
      <Popover.Trigger asChild>
        <Button
          type="button"
          variant="ghost"
          aria-label={compact ? `预览${alt}` : '预览头像'}
          aria-busy={pending}
          disabled={pending}
          className={cn(
            frame,
            'relative cursor-zoom-in overflow-hidden p-0 hover:bg-transparent focus-visible:ring-2 focus-visible:ring-ring disabled:opacity-100',
          )}
        >
          {pending ? (
            <span
              role="status"
              aria-label="正在加载头像"
              className="absolute inset-0 flex items-center justify-center"
            >
              {spinner}
            </span>
          ) : null}
          <img
            className={cn(
              'block size-full motion-safe:transition-opacity motion-safe:duration-200',
              compact ? 'object-cover' : 'object-contain',
              pending ? 'opacity-0' : 'opacity-100',
            )}
            src={src}
            alt={alt}
            loading={compact ? 'lazy' : undefined}
            referrerPolicy="no-referrer"
            onLoad={({ currentTarget }) => {
              setStatus({
                width: currentTarget.naturalWidth || avatarPreviewLongEdge,
                height: currentTarget.naturalHeight || avatarPreviewLongEdge,
              });
            }}
            onError={() => {
              setStatus('failed');
            }}
          />
        </Button>
      </Popover.Trigger>
      {typeof status === 'object' ? (
        <Popover.Portal>
          <Popover.Content
            aria-label="头像预览"
            sideOffset={6}
            collisionPadding={12}
            className="glass-panel menu-motion z-[60] overflow-hidden rounded-xl border bg-popover shadow-popover outline-none"
          >
            <AvatarPreview src={src} alt={alt} size={status} />
          </Popover.Content>
        </Popover.Portal>
      ) : null}
    </Popover.Root>
  );
}

function AvatarPreview({ src, alt, size }: { src: string; alt: string; size: AvatarSize }) {
  const [failed, setFailed] = useState(false);
  if (failed) return <p className="p-3 text-muted-foreground">无法显示头像</p>;

  // 根据原图比例约束宽度，同时为弹层边框保留空间。
  const { width, height } = size;
  const previewWidth = (width * avatarPreviewLongEdge) / Math.max(width, height);
  const availableWidth = 'var(--radix-popover-content-available-width, 100vw)';
  const availableHeight = 'var(--radix-popover-content-available-height, 100dvh)';
  const fitWidth = `calc(${availableWidth} - 2px)`;
  const fitHeight = `calc((${availableHeight} - 2px) * ${String(width / height)})`;
  return (
    <img
      src={src}
      alt={alt}
      width={width}
      height={height}
      className="block h-auto object-contain"
      style={{ width: `min(${String(previewWidth)}px, ${fitWidth}, ${fitHeight})` }}
      referrerPolicy="no-referrer"
      onError={() => {
        setFailed(true);
      }}
    />
  );
}
