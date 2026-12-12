import { useMemo, useState } from 'react';
import { ArrowRight, Pencil, X } from 'lucide-react';
import { api, ApiError } from '../api/client';
import type { FileEntry } from '../types';

interface BulkRenameModalProps {
  files: FileEntry[];
  onDone: (count: number) => void;
  onClose: () => void;
}

type Mode = 'prefix' | 'suffix' | 'replace' | 'sequence';

function splitExt(name: string): [string, string] {
  const dot = name.lastIndexOf('.');
  if (dot <= 0) return [name, ''];
  return [name.slice(0, dot), name.slice(dot)];
}

export function BulkRenameModal({ files, onDone, onClose }: BulkRenameModalProps) {
  const [mode, setMode] = useState<Mode>('sequence');
  const [value, setValue] = useState('item_');
  const [replaceWith, setReplaceWith] = useState('');
  const [startIndex, setStartIndex] = useState(1);
  const [padWidth, setPadWidth] = useState(3);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');

  const previews = useMemo(() => {
    return files.map((f, idx) => {
      const [stem, ext] = splitExt(f.name);
      let nextName = f.name;
      if (mode === 'prefix') {
        nextName = value + f.name;
      } else if (mode === 'suffix') {
        nextName = stem + value + ext;
      } else if (mode === 'replace') {
        nextName = (value ? stem.split(value).join(replaceWith) : stem) + ext;
      } else if (mode === 'sequence') {
        const prefix = value.trim() || 'file_';
        const num = String(startIndex + idx).padStart(Math.max(1, padWidth), '0');
        nextName = `${prefix}${num}${ext}`;
      }
      return { file: f, nextName };
    });
  }, [files, mode, value, replaceWith, startIndex, padWidth]);

  async function handleApply() {
    setBusy(true);
    setError('');
    try {
      const res = await api.bulkRename({
        paths: files.map((f) => f.path),
        mode,
        value,
        replaceWith,
        startIndex,
        padWidth,
      });
      onDone(res.renamed.length);
      onClose();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Bulk rename failed');
    } finally {
      setBusy(false);
    }
  }

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-black/70 p-4 backdrop-blur-xs"
      onClick={onClose}
    >
      <div
        className="flex max-h-[85vh] w-full max-w-xl flex-col rounded-2xl border border-zinc-800 bg-zinc-900 shadow-2xl"
        onClick={(e) => e.stopPropagation()}
      >
        <div className="flex items-center justify-between border-b border-zinc-800 px-4 py-3">
          <div className="flex items-center gap-2">
            <Pencil className="h-4 w-4 text-indigo-400" />
            <h2 className="text-sm font-semibold text-zinc-100">
              Bulk Rename ({files.length} files)
            </h2>
          </div>
          <button
            type="button"
            onClick={onClose}
            className="rounded-lg p-1 text-zinc-400 hover:bg-zinc-800 hover:text-zinc-100"
          >
            <X className="h-4 w-4" />
          </button>
        </div>

        <div className="space-y-3 border-b border-zinc-800 p-4">
          <div className="grid grid-cols-4 gap-1.5">
            {(['sequence', 'prefix', 'suffix', 'replace'] as Mode[]).map((m) => (
              <button
                key={m}
                type="button"
                onClick={() => {
                  setMode(m);
                  if (m === 'sequence' && !value) setValue('item_');
                  if (m !== 'sequence' && value === 'item_') setValue('');
                }}
                className={`rounded-lg py-1.5 text-xs font-medium capitalize transition ${
                  mode === m
                    ? 'bg-indigo-600 text-white'
                    : 'bg-zinc-800/80 text-zinc-300 hover:bg-zinc-800'
                }`}
              >
                {m}
              </button>
            ))}
          </div>

          {mode === 'sequence' && (
            <div className="grid grid-cols-3 gap-2">
              <div className="col-span-1 sm:col-span-1">
                <label className="mb-1 block text-[11px] text-zinc-400">Base prefix</label>
                <input
                  type="text"
                  value={value}
                  onChange={(e) => setValue(e.target.value)}
                  placeholder="trip_"
                  className="w-full rounded-lg border border-zinc-700 bg-zinc-950 px-2.5 py-1.5 text-xs text-zinc-100 focus:border-indigo-500 focus:outline-none"
                />
              </div>
              <div>
                <label className="mb-1 block text-[11px] text-zinc-400">Start #</label>
                <input
                  type="number"
                  min={0}
                  value={startIndex}
                  onChange={(e) => setStartIndex(Number(e.target.value) || 0)}
                  className="w-full rounded-lg border border-zinc-700 bg-zinc-950 px-2.5 py-1.5 text-xs text-zinc-100 focus:border-indigo-500 focus:outline-none"
                />
              </div>
              <div>
                <label className="mb-1 block text-[11px] text-zinc-400">Digits</label>
                <input
                  type="number"
                  min={1}
                  max={6}
                  value={padWidth}
                  onChange={(e) => setPadWidth(Math.max(1, Math.min(6, Number(e.target.value) || 1)))}
                  className="w-full rounded-lg border border-zinc-700 bg-zinc-950 px-2.5 py-1.5 text-xs text-zinc-100 focus:border-indigo-500 focus:outline-none"
                />
              </div>
            </div>
          )}

          {(mode === 'prefix' || mode === 'suffix') && (
            <div>
              <label className="mb-1 block text-[11px] text-zinc-400">
                {mode === 'prefix' ? 'Text to prepend before filename' : 'Text to append before extension'}
              </label>
              <input
                type="text"
                value={value}
                onChange={(e) => setValue(e.target.value)}
                autoFocus
                placeholder={mode === 'prefix' ? '2026_' : '_edited'}
                className="w-full rounded-lg border border-zinc-700 bg-zinc-950 px-2.5 py-1.5 text-xs text-zinc-100 focus:border-indigo-500 focus:outline-none"
              />
            </div>
          )}

          {mode === 'replace' && (
            <div className="grid grid-cols-2 gap-2">
              <div>
                <label className="mb-1 block text-[11px] text-zinc-400">Find in name</label>
                <input
                  type="text"
                  value={value}
                  onChange={(e) => setValue(e.target.value)}
                  autoFocus
                  placeholder="IMG_"
                  className="w-full rounded-lg border border-zinc-700 bg-zinc-950 px-2.5 py-1.5 text-xs text-zinc-100 focus:border-indigo-500 focus:outline-none"
                />
              </div>
              <div>
                <label className="mb-1 block text-[11px] text-zinc-400">Replace with</label>
                <input
                  type="text"
                  value={replaceWith}
                  onChange={(e) => setReplaceWith(e.target.value)}
                  placeholder="photo_"
                  className="w-full rounded-lg border border-zinc-700 bg-zinc-950 px-2.5 py-1.5 text-xs text-zinc-100 focus:border-indigo-500 focus:outline-none"
                />
              </div>
            </div>
          )}
        </div>

        {/* Live preview */}
        <div className="flex-1 overflow-y-auto p-3 space-y-1 min-h-[160px]">
          <p className="mb-1 text-[11px] font-medium uppercase tracking-wider text-zinc-500">
            Preview
          </p>
          {previews.slice(0, 100).map(({ file, nextName }) => (
            <div
              key={file.path}
              className="flex items-center gap-2 rounded-lg bg-zinc-950/60 px-2.5 py-1.5 text-xs font-mono"
            >
              <span className="truncate text-zinc-400 flex-1">{file.name}</span>
              <ArrowRight className="h-3 w-3 shrink-0 text-zinc-600" />
              <span
                className={`truncate flex-1 ${
                  nextName !== file.name ? 'text-indigo-300' : 'text-zinc-500'
                }`}
              >
                {nextName}
              </span>
            </div>
          ))}
          {previews.length > 100 && (
            <p className="pt-1 text-center text-[11px] text-zinc-500">
              ...and {previews.length - 100} more files
            </p>
          )}
        </div>

        {error && (
          <div className="mx-4 mb-2 rounded-lg border border-red-500/30 bg-red-500/10 px-3 py-1.5 text-xs text-red-300">
            {error}
          </div>
        )}

        <div className="flex items-center justify-end gap-2 border-t border-zinc-800 px-4 py-3">
          <button
            type="button"
            onClick={onClose}
            className="rounded-lg px-3 py-1.5 text-xs text-zinc-400 hover:bg-zinc-800 hover:text-zinc-200"
          >
            Cancel
          </button>
          <button
            type="button"
            disabled={busy}
            onClick={() => void handleApply()}
            className="rounded-lg bg-indigo-600 px-4 py-1.5 text-xs font-medium text-white hover:bg-indigo-500 disabled:opacity-50"
          >
            {busy ? 'Renaming...' : `Rename ${files.length} files`}
          </button>
        </div>
      </div>
    </div>
  );
}
