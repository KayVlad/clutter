import { useCallback, useEffect, useState } from 'react';
import {
  ChevronDown,
  ChevronRight,
  Folder,
  FolderPlus,
  HardDrive,
  Lock,
  RefreshCw,
  Search,
  X,
} from 'lucide-react';
import { api, ApiError } from '../api/client';
import type { DirNode } from '../types';

interface MoveModalProps {
  itemCount: number;
  title?: string;
  initialDir: string;
  excludePrefix?: string;
  multiMount?: boolean;
  onConfirm: (targetDir: string) => Promise<void>;
  onClose: () => void;
  onFolderCreated: () => void;
}

export function MoveModal({
  itemCount,
  title,
  initialDir,
  excludePrefix,
  multiMount,
  onConfirm,
  onClose,
  onFolderCreated,
}: MoveModalProps) {
  const [childrenMap, setChildrenMap] = useState<Record<string, DirNode[]>>({});
  const [expanded, setExpanded] = useState<Record<string, boolean>>({});
  const [loadingMap, setLoadingMap] = useState<Record<string, boolean>>({});
  const [selected, setSelected] = useState<string>(initialDir);
  const [filter, setFilter] = useState('');
  const [newFolderName, setNewFolderName] = useState('');
  const [creating, setCreating] = useState(false);
  const [moving, setMoving] = useState(false);
  const [error, setError] = useState('');

  const loadChildren = useCallback(async (dirPath: string) => {
    setLoadingMap((prev) => ({ ...prev, [dirPath]: true }));
    try {
      const res = await api.tree(dirPath);
      setChildrenMap((prev) => ({ ...prev, [dirPath]: res.children }));
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Failed to load folders');
    } finally {
      setLoadingMap((prev) => ({ ...prev, [dirPath]: false }));
    }
  }, []);

  // Load root immediately (0 disk I/O in multi-mount mode!) and only expand initialDir's ancestors
  useEffect(() => {
    void loadChildren('');
    if (initialDir) {
      const parts = initialDir.split('/');
      let acc = '';
      const exp: Record<string, boolean> = {};
      for (let i = 0; i < parts.length; i++) {
        acc = acc ? `${acc}/${parts[i]}` : parts[i];
        exp[acc] = true;
        void loadChildren(acc);
      }
      setExpanded(exp);
    }
  }, [initialDir, loadChildren]);

  function toggleExpand(dirPath: string) {
    const willOpen = !expanded[dirPath];
    setExpanded((prev) => ({ ...prev, [dirPath]: willOpen }));
    if (willOpen && !childrenMap[dirPath]) {
      void loadChildren(dirPath);
    }
  }

  function isExcluded(dirPath: string) {
    return !!(
      excludePrefix &&
      (dirPath === excludePrefix || dirPath.startsWith(excludePrefix + '/'))
    );
  }

  async function handleCreateFolder() {
    const clean = newFolderName.trim().replace(/^\/+|\/+$/g, '');
    if (!clean) return;
    if (multiMount && !selected) {
      setError('Select a mount before creating a subfolder');
      return;
    }
    setCreating(true);
    setError('');
    try {
      const fullPath = selected ? `${selected}/${clean}` : clean;
      const res = await api.createFolder(fullPath);
      setNewFolderName('');
      await loadChildren(selected);
      setExpanded((prev) => ({ ...prev, [selected]: true }));
      setSelected(res.path);
      onFolderCreated();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Could not create folder');
    } finally {
      setCreating(false);
    }
  }

  async function handleConfirm() {
    if (multiMount && !selected) {
      setError('Select a destination mount or folder');
      return;
    }
    setMoving(true);
    setError('');
    try {
      await onConfirm(selected);
      onClose();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Move failed');
    } finally {
      setMoving(false);
    }
  }

  const q = filter.trim().toLowerCase();

  function renderTree(parentPath: string, depth: number) {
    const nodes = childrenMap[parentPath];
    if (!nodes || nodes.length === 0) return null;

    return nodes.map((node) => {
      if (isExcluded(node.path)) return null;
      const displayName = node.label || node.name;
      const isOpen = !!expanded[node.path];
      const isLoading = !!loadingMap[node.path];
      const isSelected = selected === node.path;
      const matchesSelf =
        !q ||
        displayName.toLowerCase().includes(q) ||
        node.path.toLowerCase().includes(q);
      const renderedChildren = isOpen && node.hasChildren ? renderTree(node.path, depth + 1) : null;
      const hasMatchingChildren = Array.isArray(renderedChildren)
        ? renderedChildren.some(Boolean)
        : !!renderedChildren;

      if (q && !matchesSelf && !hasMatchingChildren) return null;

      return (
        <div key={node.path}>
          <div
            style={{ paddingLeft: `${depth * 16 + 8}px` }}
            onClick={() => {
              if (!node.readOnly) setSelected(node.path);
            }}
            className={`flex w-full items-center gap-1.5 rounded-lg pr-2.5 py-1.5 text-left text-xs transition ${
              node.readOnly
                ? 'cursor-not-allowed opacity-50 text-zinc-400'
                : isSelected
                  ? 'cursor-pointer bg-indigo-500/20 text-indigo-200 font-medium ring-1 ring-indigo-500/40'
                  : 'cursor-pointer text-zinc-300 hover:bg-zinc-800/80'
            }`}
          >
            <button
              type="button"
              aria-label={isOpen ? 'Collapse' : 'Expand'}
              onClick={(e) => {
                e.stopPropagation();
                if (node.hasChildren) toggleExpand(node.path);
              }}
              className={`flex h-5 w-5 shrink-0 items-center justify-center rounded hover:bg-zinc-700/60 ${
                node.hasChildren ? 'text-zinc-400' : 'opacity-0 pointer-events-none'
              }`}
            >
              {isLoading ? (
                <RefreshCw className="h-3 w-3 animate-spin text-zinc-500" />
              ) : isOpen ? (
                <ChevronDown className="h-3.5 w-3.5" />
              ) : (
                <ChevronRight className="h-3.5 w-3.5" />
              )}
            </button>

            {node.isMount ? (
              <HardDrive className="h-3.5 w-3.5 shrink-0 text-sky-400" />
            ) : (
              <Folder className="h-3.5 w-3.5 shrink-0 text-amber-400/80" />
            )}

            <span title={`/${node.path}`} className="truncate flex-1">
              {displayName}
            </span>

            {node.readOnly && (
              <span title="Read-only mount" className="flex items-center gap-0.5 text-[10px] text-amber-400/80">
                <Lock className="h-3 w-3" />
                RO
              </span>
            )}
          </div>
          {renderedChildren}
        </div>
      );
    });
  }

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-black/70 p-4 backdrop-blur-xs"
      onClick={onClose}
    >
      <div
        className="flex max-h-[85vh] w-full max-w-md flex-col rounded-2xl border border-zinc-800 bg-zinc-900 shadow-2xl"
        onClick={(e) => e.stopPropagation()}
      >
        <div className="flex items-center justify-between border-b border-zinc-800 px-4 py-3">
          <h2 className="text-sm font-semibold text-zinc-100">
            {title || `Move ${itemCount === 1 ? '1 file' : `${itemCount} files`} to folder`}
          </h2>
          <button
            type="button"
            onClick={onClose}
            className="rounded-lg p-1 text-zinc-400 hover:bg-zinc-800 hover:text-zinc-100"
          >
            <X className="h-4 w-4" />
          </button>
        </div>

        <div className="p-3 space-y-2 border-b border-zinc-800/80">
          <div className="relative">
            <Search className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-zinc-500" />
            <input
              type="text"
              value={filter}
              onChange={(e) => setFilter(e.target.value)}
              placeholder="Filter loaded folders (expand mounts on demand)..."
              autoFocus
              className="w-full rounded-lg border border-zinc-700 bg-zinc-950 pl-8 pr-3 py-1.5 text-xs text-zinc-100 placeholder-zinc-500 focus:border-indigo-500 focus:outline-none"
            />
          </div>

          <div className="flex gap-1.5">
            <input
              type="text"
              value={newFolderName}
              onChange={(e) => setNewFolderName(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === 'Enter') {
                  e.preventDefault();
                  void handleCreateFolder();
                }
              }}
              disabled={multiMount && !selected}
              placeholder={
                multiMount && !selected
                  ? 'Select a mount first to create a subfolder...'
                  : `New subfolder inside ${selected || '/'}...`
              }
              className="flex-1 rounded-lg border border-zinc-800 bg-zinc-950 px-2.5 py-1.5 text-xs text-zinc-100 placeholder-zinc-500 focus:border-indigo-500 focus:outline-none disabled:opacity-50"
            />
            <button
              type="button"
              disabled={!newFolderName.trim() || creating || (multiMount && !selected)}
              onClick={() => void handleCreateFolder()}
              className="flex items-center gap-1 rounded-lg border border-zinc-700 bg-zinc-800 px-2.5 py-1.5 text-xs font-medium text-zinc-200 hover:bg-zinc-700 disabled:opacity-40"
            >
              <FolderPlus className="h-3.5 w-3.5" />
              Create
            </button>
          </div>
        </div>

        <div className="flex-1 overflow-y-auto p-2 space-y-0.5 min-h-[200px]">
          {!multiMount && (!q || '/'.includes(q) || 'root'.includes(q)) && (
            <button
              type="button"
              onClick={() => setSelected('')}
              className={`flex w-full items-center gap-2 rounded-lg px-2.5 py-2 text-left text-xs transition ${
                selected === ''
                  ? 'bg-indigo-500/20 text-indigo-200 font-medium ring-1 ring-indigo-500/40'
                  : 'text-zinc-300 hover:bg-zinc-800/80'
              }`}
            >
              <HardDrive className="h-3.5 w-3.5 shrink-0 text-indigo-400" />
              <span className="truncate font-mono">/ (root)</span>
            </button>
          )}

          {renderTree('', multiMount ? 0 : 1)}

          {loadingMap[''] && !childrenMap[''] && (
            <p className="py-6 text-center text-xs text-zinc-500">Loading mounts...</p>
          )}
        </div>

        {error && (
          <div className="mx-3 mb-2 rounded-lg border border-red-500/30 bg-red-500/10 px-3 py-1.5 text-xs text-red-300">
            {error}
          </div>
        )}

        <div className="flex items-center justify-between border-t border-zinc-800 px-4 py-3">
          <span className="truncate text-xs text-zinc-400 font-mono max-w-[200px]">
            Target: {selected ? `/${selected}` : multiMount ? '(pick a mount)' : '/'}
          </span>
          <div className="flex items-center gap-2">
            <button
              type="button"
              onClick={onClose}
              className="rounded-lg px-3 py-1.5 text-xs text-zinc-400 hover:bg-zinc-800 hover:text-zinc-200"
            >
              Cancel
            </button>
            <button
              type="button"
              disabled={moving || (multiMount && !selected)}
              onClick={() => void handleConfirm()}
              className="rounded-lg bg-indigo-600 px-3.5 py-1.5 text-xs font-medium text-white hover:bg-indigo-500 disabled:opacity-50"
            >
              {moving ? 'Moving...' : 'Move here'}
            </button>
          </div>
        </div>
      </div>
    </div>
  );
}
