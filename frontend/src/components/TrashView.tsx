import { useCallback, useEffect, useMemo, useState } from 'react';
import {
  Check,
  Clock,
  File,
  FileCode2,
  FileText,
  Film,
  Folder,
  Image as ImageIcon,
  Menu,
  Music,
  RefreshCw,
  RotateCcw,
  Search,
  Trash2,
  X,
} from 'lucide-react';
import { api, ApiError, trashThumbUrl } from '../api/client';
import type { FileCategory, TrashItem } from '../types';
import { formatBytes, formatDateTime } from '../utils/format';

interface TrashViewProps {
  onOpenMobileMenu: () => void;
  onCountChange: (count: number) => void;
  onRestoredAny: () => void;
  onNotify: (msg: string, isError?: boolean) => void;
}

function CategoryBadgeIcon({ category }: { category: FileCategory | 'folder' }) {
  const cls = 'h-5 w-5';
  switch (category) {
    case 'folder':
      return <Folder className={`${cls} text-amber-400`} />;
    case 'image':
      return <ImageIcon className={`${cls} text-sky-400`} />;
    case 'video':
      return <Film className={`${cls} text-purple-400`} />;
    case 'audio':
      return <Music className={`${cls} text-emerald-400`} />;
    case 'pdf':
      return <FileText className={`${cls} text-rose-400`} />;
    case 'markdown':
      return <FileText className={`${cls} text-indigo-400`} />;
    case 'text':
      return <FileCode2 className={`${cls} text-amber-400`} />;
    default:
      return <File className={`${cls} text-zinc-400`} />;
  }
}

function formatExpiry(expiresAt?: number): string {
  if (!expiresAt) return '';
  const diffMs = expiresAt - Date.now();
  if (diffMs <= 0) return 'Purging soon';
  const days = Math.ceil(diffMs / (24 * 60 * 60 * 1000));
  if (days <= 1) return 'Expires today';
  return `${days}d left`;
}

function TrashThumbnail({ item }: { item: TrashItem }) {
  const [failed, setFailed] = useState(false);

  if (item.hasThumb && !failed) {
    return (
      <img
        src={trashThumbUrl(item.id)}
        alt={item.name}
        loading="lazy"
        onError={() => setFailed(true)}
        className="h-full w-full object-cover"
      />
    );
  }
  return <CategoryBadgeIcon category={item.category} />;
}

export function TrashView({
  onOpenMobileMenu,
  onCountChange,
  onRestoredAny,
  onNotify,
}: TrashViewProps) {
  const [items, setItems] = useState<TrashItem[]>([]);
  const [totalSize, setTotalSize] = useState(0);
  const [retentionDays, setRetentionDays] = useState(30);
  const [loading, setLoading] = useState(true);
  const [search, setSearch] = useState('');
  const [selectedIds, setSelectedIds] = useState<Set<string>>(new Set());
  const [busy, setBusy] = useState(false);

  const loadTrash = useCallback(async () => {
    setLoading(true);
    try {
      const res = await api.trashList();
      setItems(res.items);
      setTotalSize(res.totalSize);
      setRetentionDays(res.retentionDays);
      onCountChange(res.count);
      setSelectedIds((prev) => {
        const valid = new Set(res.items.map((i) => i.id));
        const next = new Set<string>();
        prev.forEach((id) => {
          if (valid.has(id)) next.add(id);
        });
        return next;
      });
    } catch (err) {
      onNotify(err instanceof ApiError ? err.message : 'Failed to load trash', true);
    } finally {
      setLoading(false);
    }
  }, [onCountChange, onNotify]);

  useEffect(() => {
    void loadTrash();
  }, [loadTrash]);

  const filteredItems = useMemo(() => {
    const q = search.trim().toLowerCase();
    if (!q) return items;
    return items.filter(
      (it) =>
        it.name.toLowerCase().includes(q) ||
        it.originalPath.toLowerCase().includes(q)
    );
  }, [items, search]);

  function toggleSelect(id: string) {
    setSelectedIds((prev) => {
      const next = new Set(prev);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });
  }

  async function handleRestore(ids: string[]) {
    if (ids.length === 0) return;
    setBusy(true);
    try {
      const res = await api.trashRestore(ids);
      if (res.restored.length > 0) {
        onNotify(
          res.restored.length === 1
            ? `Restored to ${res.restored[0].restoredPath}`
            : `Restored ${res.restored.length} files`
        );
        onRestoredAny();
      }
      if (res.errors.length > 0) {
        onNotify(`${res.errors.length} failed: ${res.errors[0].error}`, true);
      }
      await loadTrash();
    } catch (err) {
      onNotify(err instanceof ApiError ? err.message : 'Restore failed', true);
    } finally {
      setBusy(false);
    }
  }

  async function handlePurge(ids: string[]) {
    if (ids.length === 0) return;
    const ok = window.confirm(
      `Permanently purge ${ids.length === 1 ? 'this file' : `${ids.length} files`}? This cannot be undone.`
    );
    if (!ok) return;
    setBusy(true);
    try {
      const res = await api.trashPurge(ids);
      if (res.purged.length > 0) {
        onNotify(
          `Permanently purged ${res.purged.length} file${res.purged.length === 1 ? '' : 's'}`
        );
      }
      if (res.errors.length > 0) {
        onNotify(`${res.errors.length} failed: ${res.errors[0].error}`, true);
      }
      await loadTrash();
    } catch (err) {
      onNotify(err instanceof ApiError ? err.message : 'Purge failed', true);
    } finally {
      setBusy(false);
    }
  }

  async function handleEmptyTrash() {
    if (items.length === 0) return;
    const ok = window.confirm(
      `Empty Trash and permanently delete all ${items.length} file(s) (${formatBytes(totalSize)})? This cannot be undone.`
    );
    if (!ok) return;
    setBusy(true);
    try {
      const res = await api.trashEmpty();
      onNotify(`Emptied Trash (${res.purgedCount} file${res.purgedCount === 1 ? '' : 's'} purged)`);
      await loadTrash();
    } catch (err) {
      onNotify(err instanceof ApiError ? err.message : 'Empty trash failed', true);
    } finally {
      setBusy(false);
    }
  }

  const selectedArray = Array.from(selectedIds);

  return (
    <div className="flex flex-1 flex-col overflow-hidden">
      {/* Header */}
      <header className="shrink-0 border-b border-zinc-800/90 bg-zinc-950/90 px-3 py-3 sm:px-5">
        <div className="flex flex-wrap items-center gap-3">
          <button
            type="button"
            onClick={onOpenMobileMenu}
            className="rounded-lg p-1.5 text-zinc-400 hover:bg-zinc-800 hover:text-zinc-100 lg:hidden"
            title="Folders"
          >
            <Menu className="h-5 w-5" />
          </button>

          <div className="flex items-center gap-2.5">
            <div className="flex h-8 w-8 items-center justify-center rounded-lg bg-red-500/15 text-red-400 ring-1 ring-red-500/25">
              <Trash2 className="h-4 w-4" />
            </div>
            <div>
              <h1 className="text-sm font-semibold text-zinc-100">Trash</h1>
              <p className="text-[11px] text-zinc-400">
                {items.length} item{items.length === 1 ? '' : 's'} · {formatBytes(totalSize)}
              </p>
            </div>
          </div>

          <div className="flex items-center gap-1.5 rounded-full border border-zinc-800 bg-zinc-900 px-2.5 py-1 text-[11px] text-zinc-400">
            <Clock className="h-3 w-3 text-amber-400" />
            {retentionDays > 0
              ? `Auto-purges after ${retentionDays} day${retentionDays === 1 ? '' : 's'}`
              : 'Auto-purge disabled'}
          </div>

          <div className="ml-auto flex flex-wrap items-center gap-2">
            <div className="relative">
              <Search className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-zinc-500" />
              <input
                type="text"
                value={search}
                onChange={(e) => setSearch(e.target.value)}
                placeholder="Filter trash..."
                className="w-40 sm:w-48 rounded-lg border border-zinc-800 bg-zinc-900 pl-8 pr-7 py-1.5 text-xs text-zinc-100 placeholder-zinc-500 focus:border-indigo-500 focus:outline-none"
              />
              {search && (
                <button
                  type="button"
                  onClick={() => setSearch('')}
                  className="absolute right-2 top-1/2 -translate-y-1/2 text-zinc-500 hover:text-zinc-200"
                >
                  <X className="h-3.5 w-3.5" />
                </button>
              )}
            </div>

            <button
              type="button"
              disabled={loading || busy}
              onClick={() => void loadTrash()}
              title="Refresh trash"
              className="rounded-lg border border-zinc-800 bg-zinc-900 p-1.5 text-zinc-300 hover:bg-zinc-800 hover:text-white disabled:opacity-50"
            >
              <RefreshCw className={`h-4 w-4 ${loading ? 'animate-spin' : ''}`} />
            </button>

            <button
              type="button"
              disabled={items.length === 0 || busy}
              onClick={() => void handleEmptyTrash()}
              className="flex items-center gap-1.5 rounded-lg border border-red-500/35 bg-red-500/15 px-3 py-1.5 text-xs font-medium text-red-200 hover:bg-red-500/25 disabled:opacity-40"
            >
              <Trash2 className="h-3.5 w-3.5" />
              Empty Trash
            </button>
          </div>
        </div>
      </header>

      {/* Body */}
      <div className="relative flex-1 overflow-y-auto p-3 sm:p-5 pb-24">
        {loading && items.length === 0 ? (
          <div className="flex h-full items-center justify-center text-xs text-zinc-500">
            Loading trash...
          </div>
        ) : filteredItems.length === 0 ? (
          <div className="flex h-full flex-col items-center justify-center gap-2 text-center">
            <Trash2 className="h-9 w-9 text-zinc-700" />
            <p className="text-sm font-medium text-zinc-300">
              {items.length === 0 ? 'Trash is empty' : 'No matching trashed files'}
            </p>
            <p className="max-w-xs text-xs text-zinc-500">
              Deleted files land here first so you can restore them anytime before they expire.
            </p>
          </div>
        ) : (
          <div className="overflow-hidden rounded-xl border border-zinc-800/90 bg-zinc-900/40">
            <table className="w-full text-left text-xs">
              <thead className="border-b border-zinc-800 bg-zinc-900/80 text-[11px] uppercase tracking-wider text-zinc-400">
                <tr>
                  <th className="w-10 px-3 py-2.5">
                    <button
                      type="button"
                      onClick={() => {
                        if (selectedIds.size === filteredItems.length) {
                          setSelectedIds(new Set());
                        } else {
                          setSelectedIds(new Set(filteredItems.map((i) => i.id)));
                        }
                      }}
                      className={`flex h-4.5 w-4.5 items-center justify-center rounded border transition ${
                        selectedIds.size > 0 && selectedIds.size === filteredItems.length
                          ? 'border-indigo-400 bg-indigo-600 text-white'
                          : 'border-zinc-600 bg-zinc-900 text-transparent hover:border-zinc-400'
                      }`}
                    >
                      <Check className="h-3 w-3" />
                    </button>
                  </th>
                  <th className="px-3 py-2.5">File</th>
                  <th className="hidden md:table-cell px-3 py-2.5">Original Path</th>
                  <th className="hidden sm:table-cell px-3 py-2.5 text-right">Size</th>
                  <th className="hidden lg:table-cell px-3 py-2.5 text-right">Deleted</th>
                  <th className="px-3 py-2.5 text-right">Actions</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-zinc-800/60">
                {filteredItems.map((item) => {
                  const isSelected = selectedIds.has(item.id);
                  const expiryText = formatExpiry(item.expiresAt);
                  return (
                    <tr
                      key={item.id}
                      onClick={() => toggleSelect(item.id)}
                      className={`cursor-pointer transition ${
                        isSelected
                          ? 'bg-indigo-500/15 text-zinc-100'
                          : 'hover:bg-zinc-800/50 text-zinc-200'
                      }`}
                    >
                      <td className="px-3 py-2.5">
                        <div
                          className={`flex h-4.5 w-4.5 items-center justify-center rounded border transition ${
                            isSelected
                              ? 'border-indigo-400 bg-indigo-600 text-white'
                              : 'border-zinc-600 bg-zinc-900 text-transparent'
                          }`}
                        >
                          <Check className="h-3 w-3" />
                        </div>
                      </td>
                      <td className="px-3 py-2.5">
                        <div className="flex items-center gap-3 min-w-0">
                          <div className="flex h-10 w-10 shrink-0 items-center justify-center overflow-hidden rounded-lg bg-zinc-800">
                            <TrashThumbnail item={item} />
                          </div>
                          <div className="min-w-0">
                            <div className="flex items-center gap-1.5">
                              <p
                                title={item.originalPath}
                                className="truncate font-medium text-zinc-100 max-w-[180px] sm:max-w-[260px]"
                              >
                                {item.name}
                              </p>
                              {item.isDir && (
                                <span className="shrink-0 rounded bg-amber-500/15 px-1.5 py-0.5 text-[10px] font-medium uppercase text-amber-300">
                                  Folder
                                </span>
                              )}
                            </div>
                            <p
                              title={item.originalDir ? `/${item.originalDir}` : '/'}
                              className="truncate font-mono text-[10px] text-zinc-500 md:hidden"
                            >
                              {item.originalDir || '/'}
                            </p>
                          </div>
                        </div>
                      </td>
                      <td className="hidden md:table-cell px-3 py-2.5 font-mono text-zinc-400">
                        <span className="truncate block max-w-[240px]" title={item.originalPath}>
                          {item.originalDir ? `${item.originalDir}/` : '/'}
                        </span>
                      </td>
                      <td className="hidden sm:table-cell px-3 py-2.5 text-right font-mono text-zinc-400">
                        {formatBytes(item.size)}
                      </td>
                      <td className="hidden lg:table-cell px-3 py-2.5 text-right text-zinc-400">
                        <div>{formatDateTime(item.deletedAt)}</div>
                        {expiryText && (
                          <div className="text-[10px] text-amber-400/90">{expiryText}</div>
                        )}
                      </td>
                      <td
                        className="px-3 py-2.5 text-right"
                        onClick={(e) => e.stopPropagation()}
                      >
                        <div className="inline-flex items-center gap-1.5">
                          <button
                            type="button"
                            disabled={busy}
                            onClick={() => void handleRestore([item.id])}
                            title="Restore to original folder"
                            className="inline-flex items-center gap-1 rounded-lg border border-emerald-500/35 bg-emerald-500/15 px-2.5 py-1 text-[11px] font-medium text-emerald-200 hover:bg-emerald-500/25 disabled:opacity-40"
                          >
                            <RotateCcw className="h-3 w-3" />
                            Restore
                          </button>
                          <button
                            type="button"
                            disabled={busy}
                            onClick={() => void handlePurge([item.id])}
                            title="Permanently delete"
                            className="inline-flex items-center gap-1 rounded-lg border border-zinc-700 bg-zinc-800/80 px-2 py-1 text-[11px] font-medium text-red-300 hover:border-red-500/40 hover:bg-red-500/20 disabled:opacity-40"
                          >
                            <Trash2 className="h-3 w-3" />
                            Purge
                          </button>
                        </div>
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        )}

        {/* Floating batch Trash bar */}
        {selectedArray.length > 0 && (
          <div className="fixed bottom-4 left-1/2 z-30 flex -translate-x-1/2 items-center gap-2 rounded-2xl border border-zinc-700/90 bg-zinc-900/95 px-4 py-2.5 shadow-2xl backdrop-blur-md">
            <span className="text-xs font-semibold text-zinc-100">
              {selectedArray.length} selected
            </span>
            <div className="h-4 w-px bg-zinc-700" />
            <button
              type="button"
              disabled={busy}
              onClick={() => void handleRestore(selectedArray)}
              className="flex items-center gap-1.5 rounded-lg bg-emerald-600 px-3 py-1.5 text-xs font-medium text-white hover:bg-emerald-500 disabled:opacity-50"
            >
              <RotateCcw className="h-3.5 w-3.5" />
              Restore
            </button>
            <button
              type="button"
              disabled={busy}
              onClick={() => void handlePurge(selectedArray)}
              className="flex items-center gap-1.5 rounded-lg bg-red-600/90 px-3 py-1.5 text-xs font-medium text-white hover:bg-red-500 disabled:opacity-50"
            >
              <Trash2 className="h-3.5 w-3.5" />
              Purge
            </button>
            <button
              type="button"
              onClick={() => setSelectedIds(new Set())}
              className="rounded-lg p-1.5 text-zinc-400 hover:bg-zinc-800 hover:text-zinc-100"
            >
              <X className="h-4 w-4" />
            </button>
          </div>
        )}
      </div>
    </div>
  );
}
