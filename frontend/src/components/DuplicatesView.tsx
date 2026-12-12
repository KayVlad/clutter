import { useCallback, useEffect, useState } from 'react';
import {
  Check,
  Copy,
  File,
  HardDrive,
  Layers,
  Lock,
  Menu,
  RefreshCw,
  Sparkles,
  Trash2,
} from 'lucide-react';
import { api, ApiError, thumbUrl } from '../api/client';
import type { DuplicateResult, FileEntry, MountInfo } from '../types';
import { formatBytes, formatDateTime } from '../utils/format';

interface DuplicatesViewProps {
  scopePath: string;
  multiMount?: boolean;
  mounts?: MountInfo[];
  readOnly: boolean;
  deleteMode: 'trash' | 'permanent';
  onOpenMobileMenu: () => void;
  onOpenFilePreview: (file: FileEntry) => void;
  onDeletedAny: (count: number) => void;
  onNotify: (msg: string, isError?: boolean) => void;
}

export function DuplicatesView({
  scopePath,
  multiMount,
  mounts = [],
  readOnly,
  deleteMode,
  onOpenMobileMenu,
  onOpenFilePreview,
  onDeletedAny,
  onNotify,
}: DuplicatesViewProps) {
  const [recursive, setRecursive] = useState(true);
  const [selectedScope, setSelectedScope] = useState(scopePath);
  const [scanWholeVolume, setScanWholeVolume] = useState(!multiMount && scopePath === '');
  const [result, setResult] = useState<DuplicateResult | null>(null);
  const [loading, setLoading] = useState(false);
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const [deleting, setDeleting] = useState(false);

  useEffect(() => {
    setSelectedScope(scopePath);
    setScanWholeVolume(!multiMount && scopePath === '');
  }, [scopePath, multiMount]);

  const effectivePath = multiMount ? selectedScope : scanWholeVolume ? '' : selectedScope;
  const needsMountPick = !!multiMount && effectivePath === '';

  const runScan = useCallback(async () => {
    if (needsMountPick) {
      setResult(null);
      setLoading(false);
      return;
    }
    setLoading(true);
    try {
      const res = await api.duplicates(effectivePath, recursive);
      setResult(res);
      setSelected(new Set());
    } catch (err) {
      onNotify(err instanceof ApiError ? err.message : 'Duplicate scan failed', true);
    } finally {
      setLoading(false);
    }
  }, [effectivePath, recursive, needsMountPick, onNotify]);

  useEffect(() => {
    void runScan();
  }, [runScan]);

  function togglePath(p: string) {
    setSelected((prev) => {
      const next = new Set(prev);
      if (next.has(p)) next.delete(p);
      else next.add(p);
      return next;
    });
  }

  function selectAllExtrasKeepOldest() {
    if (!result) return;
    const next = new Set<string>();
    for (const g of result.groups) {
      // Backend already sorts each group oldest-first
      for (let i = 1; i < g.files.length; i++) {
        next.add(g.files[i].path);
      }
    }
    setSelected(next);
  }

  async function handleDeleteSelected() {
    const paths = Array.from(selected);
    if (paths.length === 0 || readOnly) return;
    if (deleteMode === 'permanent') {
      const ok = window.confirm(
        `Permanently delete ${paths.length} duplicate file(s)? This cannot be undone.`
      );
      if (!ok) return;
    }
    setDeleting(true);
    try {
      const res = await api.delete(paths);
      onNotify(
        res.mode === 'permanent'
          ? `Deleted ${res.deleted.length} duplicate(s)`
          : `Moved ${res.deleted.length} duplicate(s) to Trash`
      );
      onDeletedAny(res.deleted.length);
      await runScan();
    } catch (err) {
      onNotify(err instanceof ApiError ? err.message : 'Delete failed', true);
    } finally {
      setDeleting(false);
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
            <div className="flex h-8 w-8 items-center justify-center rounded-lg bg-amber-500/15 text-amber-400 ring-1 ring-amber-500/25">
              <Copy className="h-4 w-4" />
            </div>
            <div>
              <h1 className="text-sm font-semibold text-zinc-100">Duplicate Finder</h1>
              <p className="text-[11px] text-zinc-400">
                {result
                  ? `${result.totalGroups} group${result.totalGroups === 1 ? '' : 's'} · ${formatBytes(result.totalReclaimableBytes)} reclaimable (scanned ${result.scannedFiles} files)`
                  : 'Exact byte-size + SHA-256 scan'}
              </p>
            </div>
          </div>

          <div className="ml-auto flex flex-wrap items-center gap-2">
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
                  onClick={() => setScanWholeVolume((v) => !v)}
                  className="rounded-lg border border-zinc-800 bg-zinc-900 px-2.5 py-1.5 text-xs text-zinc-300 hover:border-zinc-700"
                >
                  Scope: {scanWholeVolume ? '/ (all)' : `/${scopePath}`}
                </button>
              )
            )}

            <button
              type="button"
              onClick={() => setRecursive((r) => !r)}
              className={`flex items-center gap-1.5 rounded-lg border px-2.5 py-1.5 text-xs font-medium transition ${
                recursive
                  ? 'border-indigo-500/60 bg-indigo-500/20 text-indigo-200'
                  : 'border-zinc-800 bg-zinc-900 text-zinc-300'
              }`}
            >
              <Layers className="h-3.5 w-3.5" />
              Recursive
            </button>

            {!readOnly && result && result.totalGroups > 0 && (
              <button
                type="button"
                onClick={selectAllExtrasKeepOldest}
                className="flex items-center gap-1.5 rounded-lg border border-amber-500/40 bg-amber-500/15 px-3 py-1.5 text-xs font-medium text-amber-200 hover:bg-amber-500/25"
              >
                <Sparkles className="h-3.5 w-3.5" />
                Select extras (keep oldest)
              </button>
            )}

            <button
              type="button"
              disabled={loading}
              onClick={() => void runScan()}
              title="Rescan duplicates"
              className="rounded-lg border border-zinc-800 bg-zinc-900 p-1.5 text-zinc-300 hover:bg-zinc-800 hover:text-white disabled:opacity-50"
            >
              <RefreshCw className={`h-4 w-4 ${loading ? 'animate-spin' : ''}`} />
            </button>
          </div>
        </div>
      </header>

      <div className="relative flex-1 overflow-y-auto p-3 sm:p-5 pb-24 space-y-4">
        {needsMountPick ? (
          <div className="mx-auto max-w-xl py-10 space-y-4 text-center">
            <HardDrive className="mx-auto h-10 w-10 text-sky-400/80" />
            <div>
              <h2 className="text-sm font-semibold text-zinc-100">Choose a mount to scan</h2>
              <p className="mt-1 text-xs text-zinc-400">
                Only the selected mount will be read — other sleeping drives or pools stay spun down.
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
        ) : loading && !result ? (
          <div className="flex h-full items-center justify-center text-xs text-zinc-500">
            Scanning files for exact duplicates...
          </div>
        ) : !result || result.groups.length === 0 ? (
          <div className="flex h-full flex-col items-center justify-center gap-2 text-center">
            <Copy className="h-9 w-9 text-zinc-700" />
            <p className="text-sm font-medium text-zinc-300">No duplicate files found</p>
            <p className="max-w-xs text-xs text-zinc-500">
              Every non-empty file in {effectivePath ? `/${effectivePath}` : 'your mounted volume'} has unique contents.
            </p>
          </div>
        ) : (
          result.groups.map((group) => (
            <div
              key={group.hash}
              className="overflow-hidden rounded-xl border border-zinc-800/90 bg-zinc-900/45"
            >
              <div className="flex items-center justify-between border-b border-zinc-800/80 bg-zinc-900/90 px-4 py-2 text-xs">
                <span className="font-medium text-zinc-200">
                  {group.files.length} identical files · {formatBytes(group.size)} each
                </span>
                <span className="font-mono text-[11px] text-amber-300">
                  {formatBytes(group.reclaimableBytes)} reclaimable
                </span>
              </div>

              <div className="divide-y divide-zinc-800/50">
                {group.files.map((file, idx) => {
                  const isSel = selected.has(file.path);
                  return (
                    <div
                      key={file.path}
                      onClick={() => !readOnly && togglePath(file.path)}
                      className={`flex items-center gap-3 px-4 py-2.5 text-xs transition ${
                        !readOnly ? 'cursor-pointer' : ''
                      } ${isSel ? 'bg-red-500/10' : 'hover:bg-zinc-800/40'}`}
                    >
                      {!readOnly && (
                        <div
                          className={`flex h-4.5 w-4.5 shrink-0 items-center justify-center rounded border transition ${
                            isSel
                              ? 'border-red-400 bg-red-600 text-white'
                              : 'border-zinc-600 bg-zinc-950 text-transparent'
                          }`}
                        >
                          <Check className="h-3 w-3" />
                        </div>
                      )}

                      <div className="flex h-10 w-10 shrink-0 items-center justify-center overflow-hidden rounded-lg bg-zinc-800">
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
                        <div className="flex items-center gap-2">
                          <span title={file.path} className="truncate font-medium text-zinc-100">
                            {file.name}
                          </span>
                          {idx === 0 && (
                            <span className="rounded bg-emerald-500/15 px-1.5 py-0.5 text-[10px] font-medium text-emerald-300">
                              Oldest
                            </span>
                          )}
                        </div>
                        <p
                          title={`/${file.path} · ${formatDateTime(file.modTime)}`}
                          className="truncate font-mono text-[11px] text-zinc-400"
                        >
                          {file.dir ? `${file.dir}/` : '/'} · {formatDateTime(file.modTime)}
                        </p>
                      </div>

                      <button
                        type="button"
                        onClick={(e) => {
                          e.stopPropagation();
                          onOpenFilePreview(file);
                        }}
                        className="shrink-0 rounded-lg border border-zinc-700 bg-zinc-800/80 px-2.5 py-1 text-[11px] text-zinc-200 hover:bg-zinc-700"
                      >
                        Preview
                      </button>
                    </div>
                  );
                })}
              </div>
            </div>
          ))
        )}

        {!readOnly && selected.size > 0 && (
          <div className="fixed bottom-4 left-1/2 z-30 flex -translate-x-1/2 items-center gap-3 rounded-2xl border border-zinc-700 bg-zinc-900/95 px-4 py-2.5 shadow-2xl backdrop-blur-md">
            <span className="text-xs font-semibold text-zinc-100">
              {selected.size} duplicate{selected.size === 1 ? '' : 's'} selected
            </span>
            <button
              type="button"
              disabled={deleting}
              onClick={() => void handleDeleteSelected()}
              className="flex items-center gap-1.5 rounded-lg bg-red-600 px-3.5 py-1.5 text-xs font-medium text-white hover:bg-red-500 disabled:opacity-50"
            >
              <Trash2 className="h-3.5 w-3.5" />
              {deleteMode === 'permanent' ? 'Delete selected' : 'Trash selected'}
            </button>
            <button
              type="button"
              onClick={() => setSelected(new Set())}
              className="text-xs text-zinc-400 hover:text-zinc-200"
            >
              Clear
            </button>
          </div>
        )}
      </div>
    </div>
  );
}
