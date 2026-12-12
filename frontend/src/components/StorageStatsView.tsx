import { useCallback, useEffect, useState } from 'react';
import {
  File,
  Folder,
  HardDrive,
  Lock,
  Menu,
  PieChart,
  RefreshCw,
  Trash2,
} from 'lucide-react';
import { api, ApiError, thumbUrl } from '../api/client';
import type { FileEntry, MountInfo, StatsResult } from '../types';
import { formatBytes } from '../utils/format';

interface StorageStatsViewProps {
  scopePath: string;
  multiMount?: boolean;
  mounts?: MountInfo[];
  readOnly: boolean;
  deleteMode: 'trash' | 'permanent';
  onOpenMobileMenu: () => void;
  onJumpToFolder: (dirPath: string) => void;
  onOpenFilePreview: (file: FileEntry) => void;
  onDeletedAny: (count: number) => void;
  onNotify: (msg: string, isError?: boolean) => void;
}

const CATEGORY_META: Array<{ id: string; label: string; bar: string }> = [
  { id: 'video', label: 'Video', bar: 'bg-purple-500' },
  { id: 'image', label: 'Images', bar: 'bg-sky-500' },
  { id: 'audio', label: 'Audio', bar: 'bg-emerald-500' },
  { id: 'doc', label: 'Docs', bar: 'bg-indigo-500' },
  { id: 'other', label: 'Other / Archives', bar: 'bg-amber-500' },
];

export function StorageStatsView({
  scopePath,
  multiMount,
  mounts = [],
  readOnly,
  deleteMode,
  onOpenMobileMenu,
  onJumpToFolder,
  onOpenFilePreview,
  onDeletedAny,
  onNotify,
}: StorageStatsViewProps) {
  const [selectedScope, setSelectedScope] = useState(scopePath);
  const [inspectAll, setInspectAll] = useState(!multiMount && scopePath === '');
  const [stats, setStats] = useState<StatsResult | null>(null);
  const [loading, setLoading] = useState(false);

  useEffect(() => {
    setSelectedScope(scopePath);
    setInspectAll(!multiMount && scopePath === '');
  }, [scopePath, multiMount]);

  const targetPath = multiMount ? selectedScope : inspectAll ? '' : selectedScope;
  const needsMountPick = !!multiMount && targetPath === '';

  const loadStats = useCallback(async () => {
    if (needsMountPick) {
      setStats(null);
      setLoading(false);
      return;
    }
    setLoading(true);
    try {
      const res = await api.stats(targetPath);
      setStats(res);
    } catch (err) {
      onNotify(err instanceof ApiError ? err.message : 'Failed to compute storage stats', true);
    } finally {
      setLoading(false);
    }
  }, [targetPath, needsMountPick, onNotify]);

  useEffect(() => {
    void loadStats();
  }, [loadStats]);

  async function handleTrashFile(file: FileEntry) {
    if (readOnly) return;
    if (deleteMode === 'permanent') {
      if (!window.confirm(`Permanently delete ${file.name}?`)) return;
    }
    try {
      await api.delete([file.path]);
      onNotify(
        deleteMode === 'permanent' ? `Deleted ${file.name}` : `Moved ${file.name} to Trash`
      );
      onDeletedAny(1);
      await loadStats();
    } catch (err) {
      onNotify(err instanceof ApiError ? err.message : 'Delete failed', true);
    }
  }

  return (
    <div className="flex flex-1 flex-col overflow-hidden">
      <header className="shrink-0 border-b border-zinc-800/90 bg-zinc-950/90 px-3 py-3 sm:px-5">
        <div className="flex flex-wrap items-center gap-3">
          <button
            type="button"
            onClick={onOpenMobileMenu}
            className="rounded-lg p-1.5 text-zinc-400 hover:bg-zinc-800 hover:text-zinc-100 lg:hidden"
          >
            <Menu className="h-5 w-5" />
          </button>

          <div className="flex items-center gap-2.5">
            <div className="flex h-8 w-8 items-center justify-center rounded-lg bg-indigo-500/15 text-indigo-400 ring-1 ring-indigo-500/25">
              <PieChart className="h-4 w-4" />
            </div>
            <div>
              <h1 className="text-sm font-semibold text-zinc-100">Storage &amp; Largest Files</h1>
              <p className="text-[11px] text-zinc-400">
                {needsMountPick
                  ? 'Select a mount below to inspect disk usage'
                  : stats
                    ? `${stats.totalFiles} files · ${formatBytes(stats.totalBytes)} in ${stats.path ? `/${stats.path}` : '/'}${
                        stats.diskFree && stats.diskTotal
                          ? ` · ${formatBytes(stats.diskFree)} free of ${formatBytes(stats.diskTotal)}`
                          : ''
                      }`
                    : 'Calculating folder sizes...'}
              </p>
            </div>
          </div>

          <div className="ml-auto flex items-center gap-2">
            {multiMount ? (
              <select
                value={selectedScope}
                onChange={(e) => setSelectedScope(e.target.value)}
                className="rounded-lg border border-zinc-800 bg-zinc-900 px-2.5 py-1.5 text-xs text-zinc-200 focus:border-indigo-500 focus:outline-none"
              >
                <option value="">Pick a mount...</option>
                {mounts.map((m) => (
                  <option key={m.id} value={m.id}>
                    {m.name}{m.readOnly ? ' (RO)' : ''}
                  </option>
                ))}
                {selectedScope && !mounts.some((m) => m.id === selectedScope) && (
                  <option value={selectedScope}>/{selectedScope}</option>
                )}
              </select>
            ) : (
              scopePath && (
                <button
                  type="button"
                  onClick={() => setInspectAll((v) => !v)}
                  className="rounded-lg border border-zinc-800 bg-zinc-900 px-2.5 py-1.5 text-xs text-zinc-300 hover:border-zinc-700"
                >
                  Scope: {inspectAll ? '/ (all)' : `/${scopePath}`}
                </button>
              )
            )}
            <button
              type="button"
              disabled={loading}
              onClick={() => void loadStats()}
              className="rounded-lg border border-zinc-800 bg-zinc-900 p-1.5 text-zinc-300 hover:bg-zinc-800 hover:text-white disabled:opacity-50"
            >
              <RefreshCw className={`h-4 w-4 ${loading ? 'animate-spin' : ''}`} />
            </button>
          </div>
        </div>
      </header>

      <div className="flex-1 overflow-y-auto p-3 sm:p-5 space-y-6">
        {needsMountPick ? (
          <div className="mx-auto max-w-xl py-10 space-y-4 text-center">
            <HardDrive className="mx-auto h-10 w-10 text-sky-400/80" />
            <div>
              <h2 className="text-sm font-semibold text-zinc-100">Choose a mount to inspect</h2>
              <p className="mt-1 text-xs text-zinc-400">
                Only the selected mount will be scanned — other sleeping drives or pools stay spun down.
              </p>
            </div>
            <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-2 text-left">
              {mounts.map((m) => (
                <button
                  key={m.id}
                  type="button"
                  onClick={() => setSelectedScope(m.id)}
                  className="flex items-center gap-3 rounded-xl border border-zinc-800 bg-zinc-900/70 px-4 py-3 hover:border-sky-500/50 hover:bg-zinc-900 transition"
                >
                  <HardDrive className="h-5 w-5 shrink-0 text-sky-400" />
                  <div className="min-w-0 flex-1">
                    <p className="truncate text-xs font-semibold text-zinc-100">{m.name}</p>
                    <p className="truncate font-mono text-[10px] text-zinc-500">/{m.id}</p>
                  </div>
                  {m.readOnly && <Lock className="h-3.5 w-3.5 shrink-0 text-amber-400/80" />}
                </button>
              ))}
            </div>
          </div>
        ) : loading && !stats ? (
          <div className="flex h-full items-center justify-center text-xs text-zinc-500">
            Scanning disk usage...
          </div>
        ) : !stats ? null : (
          <>
            {/* Category Breakdown */}
            <section className="rounded-xl border border-zinc-800/90 bg-zinc-900/45 p-4">
              <h2 className="mb-3 text-xs font-semibold uppercase tracking-wider text-zinc-400">
                By File Type
              </h2>
              <div className="mb-4 flex h-3 w-full overflow-hidden rounded-full bg-zinc-800">
                {CATEGORY_META.map((cat) => {
                  const bytes = stats.byCategory[cat.id]?.bytes ?? 0;
                  const pct = stats.totalBytes > 0 ? (bytes / stats.totalBytes) * 100 : 0;
                  if (pct <= 0) return null;
                  return (
                    <div
                      key={cat.id}
                      style={{ width: `${pct}%` }}
                      title={`${cat.label}: ${formatBytes(bytes)}`}
                      className={cat.bar}
                    />
                  );
                })}
              </div>
              <div className="grid grid-cols-2 gap-2 sm:grid-cols-5">
                {CATEGORY_META.map((cat) => {
                  const s = stats.byCategory[cat.id] ?? { count: 0, bytes: 0 };
                  return (
                    <div
                      key={cat.id}
                      className="rounded-lg border border-zinc-800/80 bg-zinc-950/60 p-2.5"
                    >
                      <div className="flex items-center gap-1.5 text-[11px] text-zinc-400">
                        <span className={`h-2 w-2 rounded-full ${cat.bar}`} />
                        <span className="truncate">{cat.label}</span>
                      </div>
                      <p className="mt-1 font-mono text-sm font-semibold text-zinc-100">
                        {formatBytes(s.bytes)}
                      </p>
                      <p className="text-[10px] text-zinc-500">{s.count} files</p>
                    </div>
                  );
                })}
              </div>
            </section>

            {/* Folder Breakdown */}
            <section className="rounded-xl border border-zinc-800/90 bg-zinc-900/45 p-4">
              <h2 className="mb-3 text-xs font-semibold uppercase tracking-wider text-zinc-400">
                Folders by Size
              </h2>
              <div className="space-y-2">
                {stats.folders.map((folder) => {
                  const pct =
                    stats.totalBytes > 0 ? Math.round((folder.bytes / stats.totalBytes) * 100) : 0;
                  return (
                    <button
                      key={folder.name + folder.path}
                      type="button"
                      onClick={() => onJumpToFolder(folder.path)}
                      className="w-full rounded-lg border border-zinc-800/70 bg-zinc-950/50 px-3 py-2 text-left transition hover:border-zinc-700 hover:bg-zinc-900"
                    >
                      <div className="flex items-center justify-between gap-2 text-xs">
                        <div className="flex min-w-0 items-center gap-2">
                          {folder.name === '(direct files)' ? (
                            <HardDrive className="h-3.5 w-3.5 shrink-0 text-zinc-400" />
                          ) : folder.isMount ? (
                            <HardDrive className="h-3.5 w-3.5 shrink-0 text-sky-400" />
                          ) : (
                            <Folder className="h-3.5 w-3.5 shrink-0 text-amber-400/80" />
                          )}
                          <span title={folder.path || '/'} className="truncate font-medium text-zinc-200">
                            {folder.name}
                          </span>
                          {folder.isMount && (
                            <span className="shrink-0 rounded bg-sky-500/15 px-1.5 py-0.5 text-[10px] text-sky-300">
                              Mount
                            </span>
                          )}
                          {folder.readOnly && (
                            <span className="inline-flex shrink-0 items-center gap-0.5 rounded bg-amber-500/15 px-1.5 py-0.5 text-[10px] text-amber-300">
                              <Lock className="h-2.5 w-2.5" />
                              RO
                            </span>
                          )}
                          <span className="text-[10px] text-zinc-500">{folder.count} files</span>
                          {folder.diskFree && folder.diskTotal ? (
                            <span className="hidden md:inline text-[10px] font-mono text-zinc-500">
                              · {formatBytes(folder.diskFree)} free / {formatBytes(folder.diskTotal)}
                            </span>
                          ) : null}
                        </div>
                        <span className="shrink-0 font-mono text-zinc-300">
                          {formatBytes(folder.bytes)}{' '}
                          <span className="text-zinc-500">({pct}%)</span>
                        </span>
                      </div>
                      <div className="mt-1.5 h-1.5 w-full overflow-hidden rounded-full bg-zinc-800">
                        <div
                          style={{ width: `${Math.max(pct, 1)}%` }}
                          className="h-full rounded-full bg-indigo-500/80"
                        />
                      </div>
                    </button>
                  );
                })}
              </div>
            </section>

            {/* Largest Files */}
            <section className="rounded-xl border border-zinc-800/90 bg-zinc-900/45 overflow-hidden">
              <div className="border-b border-zinc-800 px-4 py-2.5">
                <h2 className="text-xs font-semibold uppercase tracking-wider text-zinc-400">
                  Top {stats.largest.length} Largest Files
                </h2>
              </div>
              <div className="divide-y divide-zinc-800/60">
                {stats.largest.map((file) => (
                  <div
                    key={file.path}
                    onClick={() => onOpenFilePreview(file)}
                    className="flex items-center gap-3 px-4 py-2.5 text-xs cursor-pointer hover:bg-zinc-800/40"
                  >
                    <div className="flex h-9 w-9 shrink-0 items-center justify-center overflow-hidden rounded-lg bg-zinc-800">
                      {file.hasThumb ? (
                        <img
                          src={thumbUrl(file.path, file.modTime)}
                          alt={file.name}
                          loading="lazy"
                          className="h-full w-full object-cover"
                        />
                      ) : (
                        <File className="h-4 w-4 text-zinc-400" />
                      )}
                    </div>
                    <div className="min-w-0 flex-1">
                      <p title={file.path} className="truncate font-medium text-zinc-100">
                        {file.name}
                      </p>
                      <p
                        title={file.dir ? `/${file.dir}` : '/'}
                        className="truncate font-mono text-[11px] text-zinc-500"
                      >
                        {file.dir ? `${file.dir}/` : '/'}
                      </p>
                    </div>
                    <span className="shrink-0 font-mono font-semibold text-zinc-200">
                      {formatBytes(file.size)}
                    </span>
                    {!readOnly && (
                      <button
                        type="button"
                        onClick={(e) => {
                          e.stopPropagation();
                          void handleTrashFile(file);
                        }}
                        title={deleteMode === 'permanent' ? 'Delete file' : 'Move to Trash'}
                        className="shrink-0 rounded-lg p-1.5 text-zinc-400 hover:bg-red-500/20 hover:text-red-300"
                      >
                        <Trash2 className="h-3.5 w-3.5" />
                      </button>
                    )}
                  </div>
                ))}
              </div>
            </section>
          </>
        )}
      </div>
    </div>
  );
}
