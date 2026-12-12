import { useCallback, useEffect, useRef, useState, type DragEvent, type MouseEvent } from 'react';
import {
  Bookmark,
  BookmarkMinus,
  BookmarkPlus,
  ChevronDown,
  ChevronRight,
  Copy,
  Folder,
  FolderInput,
  FolderOpen,
  FolderPlus,
  HardDrive,
  Layers,
  Link2,
  Lock,
  MoreVertical,
  Pencil,
  PieChart,
  RefreshCw,
  Shield,
  Trash2,
  X,
} from 'lucide-react';
import { api } from '../api/client';
import type { DirNode, ShortcutItem } from '../types';

export type SidebarSection = 'files' | 'duplicates' | 'stats' | 'trash' | 'admin';

const SIDEBAR_WIDTH_KEY = 'clutter.sidebarWidth.v1';
const MIN_SIDEBAR_W = 190;
const MAX_SIDEBAR_W = 520;
const DEFAULT_SIDEBAR_W = 256;

export interface FolderContextAction {
  onBrowseRecursive: (dirPath: string) => void;
  onCreateSubfolder: (parentPath: string) => void;
  onRenameFolder: (dirPath: string) => void;
  onMoveFolder: (dirPath: string) => void;
  onDeleteFolder: (dirPath: string) => void;
  onDuplicatesHere: (dirPath: string) => void;
  onStatsHere: (dirPath: string) => void;
  onShareFolder: (dirPath: string) => void;
  onRenameMountLabel: (mountId: string, currentLabel: string) => void;
  onToggleShortcut: (dirPath: string, defaultLabel?: string) => void;
  onRenameShortcut: (dirPath: string, currentLabel: string) => void;
  onRemoveShortcut: (dirPath: string) => void;
  onDropMoveFiles: (paths: string[], targetDir: string) => void;
}

interface SidebarTreeProps {
  currentPath: string;
  onSelectPath: (path: string) => void;
  refreshToken: number;
  mobileOpen: boolean;
  onCloseMobile: () => void;
  showTrash: boolean;
  isAdmin: boolean;
  readOnly: boolean;
  multiMount: boolean;
  shortcuts: ShortcutItem[];
  deleteMode: 'trash' | 'permanent';
  activeSection: SidebarSection;
  trashCount: number;
  onSelectSection: (section: SidebarSection) => void;
  folderActions: FolderContextAction;
}

interface ContextMenuState {
  path: string;
  name: string;
  isMount: boolean;
  readOnly: boolean;
  fromShortcut?: boolean;
  x: number;
  y: number;
}

export function SidebarTree({
  currentPath,
  onSelectPath,
  refreshToken,
  mobileOpen,
  onCloseMobile,
  showTrash,
  isAdmin,
  readOnly,
  multiMount,
  shortcuts,
  deleteMode,
  activeSection,
  trashCount,
  onSelectSection,
  folderActions,
}: SidebarTreeProps) {
  const [childrenMap, setChildrenMap] = useState<Record<string, DirNode[]>>({});
  const [expanded, setExpanded] = useState<Record<string, boolean>>({ '': true });
  const [loadingMap, setLoadingMap] = useState<Record<string, boolean>>({});
  // Tracks mounts whose children were populated purely from mount-tree-cache.json (never touched disk yet)
  const cachedOnlyRef = useRef<Record<string, boolean>>({});
  const initializedCachedRef = useRef<Record<string, boolean>>({});
  const [menu, setMenu] = useState<ContextMenuState | null>(null);
  const [dropTargetPath, setDropTargetPath] = useState<string | null>(null);
  const [sidebarWidth, setSidebarWidth] = useState<number>(() => {
    try {
      const saved = Number(localStorage.getItem(SIDEBAR_WIDTH_KEY));
      if (saved >= MIN_SIDEBAR_W && saved <= MAX_SIDEBAR_W) return saved;
    } catch {
      // ignore
    }
    return DEFAULT_SIDEBAR_W;
  });
  const [resizing, setResizing] = useState(false);
  const dragStartRef = useRef<{ x: number; w: number } | null>(null);

  useEffect(() => {
    if (!resizing) return;
    const onMove = (e: globalThis.MouseEvent) => {
      if (!dragStartRef.current) return;
      const next = Math.max(
        MIN_SIDEBAR_W,
        Math.min(MAX_SIDEBAR_W, dragStartRef.current.w + (e.clientX - dragStartRef.current.x))
      );
      setSidebarWidth(next);
    };
    const onUp = () => {
      setResizing(false);
      dragStartRef.current = null;
      setSidebarWidth((w) => {
        try {
          localStorage.setItem(SIDEBAR_WIDTH_KEY, String(w));
        } catch {
          // ignore
        }
        return w;
      });
    };
    document.body.style.cursor = 'col-resize';
    document.body.style.userSelect = 'none';
    window.addEventListener('mousemove', onMove);
    window.addEventListener('mouseup', onUp);
    return () => {
      document.body.style.cursor = '';
      document.body.style.userSelect = '';
      window.removeEventListener('mousemove', onMove);
      window.removeEventListener('mouseup', onUp);
    };
  }, [resizing]);

  const loadDir = useCallback(async (dirPath: string) => {
    setLoadingMap((prev) => ({ ...prev, [dirPath]: true }));
    try {
      const res = await api.tree(dirPath);
      if (dirPath !== '') {
        cachedOnlyRef.current[dirPath] = false;
      }
      setChildrenMap((prev) => {
        const next: Record<string, DirNode[]> = { ...prev, [dirPath]: res.children };
        if (dirPath === '') {
          // Hydrate cached top-level folder names for sleeping mounts with ZERO disk I/O
          for (const node of res.children) {
            if (node.isMount && node.cachedChildren && node.cachedChildren.length > 0) {
              if (!prev[node.path] || cachedOnlyRef.current[node.path]) {
                next[node.path] = node.cachedChildren;
                cachedOnlyRef.current[node.path] = true;
              }
            }
          }
        }
        return next;
      });
      if (dirPath === '') {
        setExpanded((prev) => {
          const next = { ...prev };
          let changed = false;
          for (const node of res.children) {
            if (
              node.isMount &&
              node.cachedChildren &&
              node.cachedChildren.length > 0 &&
              !initializedCachedRef.current[node.path]
            ) {
              initializedCachedRef.current[node.path] = true;
              next[node.path] = true;
              changed = true;
            }
          }
          return changed ? next : prev;
        });
      }
    } catch {
      // ignore transient errors
    } finally {
      setLoadingMap((prev) => ({ ...prev, [dirPath]: false }));
    }
  }, []);

  // Load root on mount and whenever refreshToken changes (NEVER wakes cached-only sleeping mounts!)
  useEffect(() => {
    void loadDir('');
    Object.keys(expanded).forEach((k) => {
      if (k !== '' && expanded[k] && !cachedOnlyRef.current[k]) {
        void loadDir(k);
      }
    });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [refreshToken, loadDir]);

  // Auto-expand ancestor folders when currentPath changes (only touches the opened mount!)
  useEffect(() => {
    if (!currentPath) return;
    const parts = currentPath.split('/');
    let acc = '';
    const toExpand: string[] = [''];
    for (let i = 0; i < parts.length; i++) {
      acc = acc ? `${acc}/${parts[i]}` : parts[i];
      toExpand.push(acc);
    }
    setExpanded((prev) => {
      const next = { ...prev };
      let changed = false;
      for (const p of toExpand) {
        if (!next[p]) {
          next[p] = true;
          changed = true;
        }
      }
      return changed ? next : prev;
    });
    for (const p of toExpand) {
      // If this mount was previously cached-only, opening it now refreshes its live top-level dirs!
      if (!childrenMap[p] || cachedOnlyRef.current[p]) {
        void loadDir(p);
      }
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [currentPath]);

  // Close context menu on Escape, click outside, or resize
  useEffect(() => {
    if (!menu) return;
    const close = () => setMenu(null);
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') close();
    };
    window.addEventListener('click', close);
    window.addEventListener('resize', close);
    window.addEventListener('keydown', onKey);
    return () => {
      window.removeEventListener('click', close);
      window.removeEventListener('resize', close);
      window.removeEventListener('keydown', onKey);
    };
  }, [menu]);

  function openContextMenu(
    e: MouseEvent,
    dirPath: string,
    name: string,
    isMount = false,
    isReadOnly = false,
    fromShortcut = false
  ) {
    e.preventDefault();
    e.stopPropagation();
    const menuWidth = 224;
    const menuHeight = 330;
    const x = Math.min(e.clientX, window.innerWidth - menuWidth - 8);
    const y = Math.min(e.clientY, window.innerHeight - menuHeight - 8);
    setMenu({
      path: dirPath,
      name,
      isMount,
      readOnly: isReadOnly,
      fromShortcut,
      x: Math.max(8, x),
      y: Math.max(8, y),
    });
  }

  function handleFolderDragOver(e: DragEvent, targetDir: string, isRo?: boolean) {
    if (readOnly || isRo || (multiMount && targetDir === '')) return;
    if (!e.dataTransfer.types.includes('application/x-clutter-paths')) return;
    e.preventDefault();
    e.dataTransfer.dropEffect = 'move';
    if (dropTargetPath !== targetDir) setDropTargetPath(targetDir);
  }

  function handleFolderDragLeave(targetDir: string) {
    if (dropTargetPath === targetDir) setDropTargetPath(null);
  }

  function handleFolderDrop(e: DragEvent, targetDir: string, isRo?: boolean) {
    setDropTargetPath(null);
    if (readOnly || isRo || (multiMount && targetDir === '')) return;
    const raw = e.dataTransfer.getData('application/x-clutter-paths');
    if (!raw) return;
    e.preventDefault();
    try {
      const paths = JSON.parse(raw);
      if (Array.isArray(paths) && paths.length > 0) {
        folderActions.onDropMoveFiles(paths, targetDir);
      }
    } catch {
      // ignore
    }
  }

  function toggleExpand(dirPath: string) {
    const willOpen = !expanded[dirPath];
    setExpanded((prev) => ({ ...prev, [dirPath]: willOpen }));
    if (willOpen && (!childrenMap[dirPath] || cachedOnlyRef.current[dirPath])) {
      void loadDir(dirPath);
    }
  }

  function handleSelect(dirPath: string) {
    setMenu(null);
    onSelectPath(dirPath);
    onCloseMobile();
  }

  function runMenuAction(fn: () => void) {
    setMenu(null);
    onCloseMobile();
    fn();
  }

  function renderNodes(parentPath: string, depth: number) {
    const nodes = childrenMap[parentPath];
    if (!nodes || nodes.length === 0) return null;

    return (
      <div className="space-y-0.5">
        {nodes.map((node) => {
          const isSelected = activeSection === 'files' && currentPath === node.path;
          const isContextTarget = menu?.path === node.path;
          const isOpen = !!expanded[node.path];
          const isLoading = !!loadingMap[node.path];
          const displayName = node.label || node.name;

          return (
            <div key={node.path}>
              <div
                style={{ paddingLeft: `${depth * 14 + 8}px` }}
                onContextMenu={(e) =>
                  openContextMenu(e, node.path, displayName, !!node.isMount, !!node.readOnly)
                }
                onDragOver={(e) => handleFolderDragOver(e, node.path, node.readOnly)}
                onDragLeave={() => handleFolderDragLeave(node.path)}
                onDrop={(e) => handleFolderDrop(e, node.path, node.readOnly)}
                className={`group flex items-center gap-1 rounded-lg pr-1.5 py-1.5 text-sm cursor-pointer transition ${
                  dropTargetPath === node.path
                    ? 'bg-emerald-500/20 text-emerald-100 ring-1 ring-emerald-400'
                    : isSelected
                      ? 'bg-indigo-500/20 text-indigo-200 font-medium'
                      : isContextTarget
                        ? 'bg-zinc-800 text-zinc-100 ring-1 ring-indigo-500/40'
                        : 'text-zinc-300 hover:bg-zinc-800/70 hover:text-zinc-100'
                }`}
                onClick={() => handleSelect(node.path)}
              >
                <button
                  type="button"
                  aria-label={isOpen ? 'Collapse folder' : 'Expand folder'}
                  onClick={(e) => {
                    e.stopPropagation();
                    if (node.hasChildren) toggleExpand(node.path);
                  }}
                  className={`flex h-5 w-5 shrink-0 items-center justify-center rounded hover:bg-zinc-700/60 ${
                    node.hasChildren ? 'text-zinc-400' : 'opacity-0 pointer-events-none'
                  }`}
                >
                  {isOpen ? (
                    <ChevronDown className="h-3.5 w-3.5" />
                  ) : (
                    <ChevronRight className="h-3.5 w-3.5" />
                  )}
                </button>

                {node.isMount ? (
                  <HardDrive
                    className={`h-4 w-4 shrink-0 ${
                      isSelected ? 'text-indigo-400' : 'text-sky-400/85'
                    }`}
                  />
                ) : isOpen || isSelected ? (
                  <FolderOpen
                    className={`h-4 w-4 shrink-0 ${
                      isSelected ? 'text-indigo-400' : 'text-amber-400/80'
                    }`}
                  />
                ) : (
                  <Folder className="h-4 w-4 shrink-0 text-amber-400/70" />
                )}

                <span
                  title={`${displayName} (/${node.path})${node.isMount ? ' — mounted volume' : ''}${node.fromCache ? ' (cached — click to open)' : ''}${node.readOnly ? ' [read-only]' : ''}`}
                  className={`truncate ml-1 flex-1 ${node.fromCache ? 'text-zinc-400' : ''}`}
                >
                  {displayName}
                </span>

                {node.readOnly && (
                  <span title="Mounted read-only (:ro)" className="shrink-0 text-amber-400/80">
                    <Lock className="h-3 w-3" />
                  </span>
                )}

                {isLoading ? (
                  <RefreshCw className="h-3 w-3 shrink-0 animate-spin text-zinc-500" />
                ) : (
                  <button
                    type="button"
                    aria-label="Folder options"
                    title="Folder options (or right-click)"
                    onClick={(e) =>
                      openContextMenu(e, node.path, displayName, !!node.isMount, !!node.readOnly)
                    }
                    className={`shrink-0 rounded p-0.5 text-zinc-400 hover:bg-zinc-700/70 hover:text-zinc-100 transition ${
                      isContextTarget ? 'opacity-100' : 'opacity-0 group-hover:opacity-100'
                    }`}
                  >
                    <MoreVertical className="h-3.5 w-3.5" />
                  </button>
                )}
              </div>

              {isOpen && node.hasChildren && renderNodes(node.path, depth + 1)}
            </div>
          );
        })}
      </div>
    );
  }

  const sidebarContent = (
    <div className="flex h-full flex-col bg-zinc-900/95 border-r border-zinc-800/90">
      <div className="flex items-center justify-between border-b border-zinc-800/80 px-3.5 py-3">
        <div className="flex items-center gap-2">
          <HardDrive className="h-4 w-4 text-indigo-400" />
          <span className="text-sm font-semibold tracking-tight text-zinc-100">
            Clutter
          </span>
        </div>
        <div className="flex items-center gap-1">
          <button
            type="button"
            title="Refresh active folder tree (sleeping mounts stay spun down)"
            onClick={() => {
              void loadDir('');
              Object.keys(expanded).forEach((k) => {
                if (k !== '' && expanded[k] && !cachedOnlyRef.current[k]) void loadDir(k);
              });
            }}
            className="rounded-lg p-1.5 text-zinc-400 hover:bg-zinc-800 hover:text-zinc-100"
          >
            <RefreshCw className="h-3.5 w-3.5" />
          </button>
          <button
            type="button"
            onClick={onCloseMobile}
            className="rounded-lg p-1.5 text-zinc-400 hover:bg-zinc-800 hover:text-zinc-100 lg:hidden"
          >
            <X className="h-4 w-4" />
          </button>
        </div>
      </div>

      <div
        className="flex-1 overflow-y-auto p-2"
        onScroll={() => menu && setMenu(null)}
      >
        {shortcuts.length > 0 && (
          <div className="mb-2.5 border-b border-zinc-800/80 pb-2">
            <p className="px-2 pb-1 text-[10px] font-semibold uppercase tracking-wider text-zinc-500">
              Shortcuts
            </p>
            <div className="space-y-0.5">
              {shortcuts.map((sc) => {
                const isSelected = activeSection === 'files' && currentPath === sc.path;
                const isDrop = dropTargetPath === `sc:${sc.path}`;
                return (
                  <div
                    key={sc.path}
                    onClick={() => handleSelect(sc.path)}
                    onContextMenu={(e) => openContextMenu(e, sc.path, sc.label, false, false, true)}
                    onDragOver={(e) => {
                      if (readOnly) return;
                      if (!e.dataTransfer.types.includes('application/x-clutter-paths')) return;
                      e.preventDefault();
                      e.dataTransfer.dropEffect = 'move';
                      if (dropTargetPath !== `sc:${sc.path}`) setDropTargetPath(`sc:${sc.path}`);
                    }}
                    onDragLeave={() => {
                      if (dropTargetPath === `sc:${sc.path}`) setDropTargetPath(null);
                    }}
                    onDrop={(e) => handleFolderDrop(e, sc.path, false)}
                    className={`group flex items-center gap-2 rounded-lg px-2 py-1.5 text-sm cursor-pointer transition ${
                      isDrop
                        ? 'bg-emerald-500/20 text-emerald-100 ring-1 ring-emerald-400'
                        : isSelected
                          ? 'bg-indigo-500/20 text-indigo-200 font-medium'
                          : 'text-zinc-300 hover:bg-zinc-800/70 hover:text-zinc-100'
                    }`}
                  >
                    <Bookmark
                      className={`h-3.5 w-3.5 shrink-0 ${
                        isSelected ? 'text-indigo-400 fill-indigo-400/30' : 'text-indigo-400/80'
                      }`}
                    />
                    <span title={`${sc.label} (/${sc.path})`} className="truncate flex-1">
                      {sc.label}
                    </span>
                    <button
                      type="button"
                      title="Remove shortcut"
                      aria-label="Remove shortcut"
                      onClick={(e) => {
                        e.stopPropagation();
                        folderActions.onRemoveShortcut(sc.path);
                      }}
                      className="shrink-0 rounded p-0.5 text-zinc-500 opacity-0 group-hover:opacity-100 hover:bg-zinc-700/70 hover:text-red-300 transition"
                    >
                      <X className="h-3 w-3" />
                    </button>
                  </div>
                );
              })}
            </div>
          </div>
        )}

        {!multiMount && (
          <div
            onClick={() => handleSelect('')}
            onContextMenu={(e) => openContextMenu(e, '', '/ (root)', true, false)}
            onDragOver={(e) => handleFolderDragOver(e, '', false)}
            onDragLeave={() => handleFolderDragLeave('')}
            onDrop={(e) => handleFolderDrop(e, '', false)}
            className={`group mb-1 flex items-center gap-2 rounded-lg px-2.5 py-2 text-sm cursor-pointer transition ${
              dropTargetPath === ''
                ? 'bg-emerald-500/20 text-emerald-100 ring-1 ring-emerald-400'
                : activeSection === 'files' && currentPath === ''
                  ? 'bg-indigo-500/20 text-indigo-200 font-medium'
                  : menu?.path === ''
                    ? 'bg-zinc-800 text-zinc-100 ring-1 ring-indigo-500/40'
                    : 'text-zinc-300 hover:bg-zinc-800/70 hover:text-zinc-100'
            }`}
          >
            <HardDrive
              className={`h-4 w-4 shrink-0 ${
                activeSection === 'files' && currentPath === '' ? 'text-indigo-400' : 'text-zinc-400'
              }`}
            />
            <span className="truncate flex-1">Mounted Volume (/)</span>
            <button
              type="button"
              aria-label="Root folder options"
              title="Folder options (or right-click)"
              onClick={(e) => openContextMenu(e, '', '/ (root)', true, false)}
              className={`shrink-0 rounded p-0.5 text-zinc-400 hover:bg-zinc-700/70 hover:text-zinc-100 transition ${
                menu?.path === '' ? 'opacity-100' : 'opacity-0 group-hover:opacity-100'
              }`}
            >
              <MoreVertical className="h-3.5 w-3.5" />
            </button>
          </div>
        )}

        {renderNodes('', multiMount ? 0 : 1)}

        {childrenMap[''] && childrenMap[''].length === 0 && (
          <p className="px-3 py-4 text-xs text-zinc-500">
            {multiMount ? 'No visible mounts configured.' : 'No subfolders in root.'}
          </p>
        )}
      </div>

      {/* Pinned utility views */}
      <div className="border-t border-zinc-800/80 p-2 space-y-0.5">
        <button
          type="button"
          onClick={() => {
            setMenu(null);
            onSelectSection('duplicates');
            onCloseMobile();
          }}
          className={`flex w-full items-center gap-2.5 rounded-lg px-2.5 py-1.5 text-sm transition ${
            activeSection === 'duplicates'
              ? 'bg-amber-500/15 text-amber-200 font-medium ring-1 ring-amber-500/30'
              : 'text-zinc-300 hover:bg-zinc-800/70 hover:text-zinc-100'
          }`}
        >
          <Copy
            className={`h-4 w-4 shrink-0 ${
              activeSection === 'duplicates' ? 'text-amber-400' : 'text-zinc-400'
            }`}
          />
          <span className="truncate">Duplicates</span>
        </button>

        <button
          type="button"
          onClick={() => {
            setMenu(null);
            onSelectSection('stats');
            onCloseMobile();
          }}
          className={`flex w-full items-center gap-2.5 rounded-lg px-2.5 py-1.5 text-sm transition ${
            activeSection === 'stats'
              ? 'bg-indigo-500/15 text-indigo-200 font-medium ring-1 ring-indigo-500/30'
              : 'text-zinc-300 hover:bg-zinc-800/70 hover:text-zinc-100'
          }`}
        >
          <PieChart
            className={`h-4 w-4 shrink-0 ${
              activeSection === 'stats' ? 'text-indigo-400' : 'text-zinc-400'
            }`}
          />
          <span className="truncate">Storage &amp; Largest</span>
        </button>

        {showTrash && (
          <button
            type="button"
            onClick={() => {
              setMenu(null);
              onSelectSection('trash');
              onCloseMobile();
            }}
            className={`flex w-full items-center gap-2.5 rounded-lg px-2.5 py-1.5 text-sm transition ${
              activeSection === 'trash'
                ? 'bg-red-500/15 text-red-200 font-medium ring-1 ring-red-500/30'
                : 'text-zinc-300 hover:bg-zinc-800/70 hover:text-zinc-100'
            }`}
          >
            <Trash2
              className={`h-4 w-4 shrink-0 ${
                activeSection === 'trash' ? 'text-red-400' : 'text-zinc-400'
              }`}
            />
            <span className="truncate">Trash</span>
            {trashCount > 0 && (
              <span
                className={`ml-auto rounded-full px-2 py-0.5 text-[10px] font-medium ${
                  activeSection === 'trash'
                    ? 'bg-red-500/30 text-red-100'
                    : 'bg-zinc-800 text-zinc-300'
                }`}
              >
                {trashCount}
              </span>
            )}
          </button>
        )}

        {isAdmin && (
          <button
            type="button"
            onClick={() => {
              setMenu(null);
              onSelectSection('admin');
              onCloseMobile();
            }}
            className={`flex w-full items-center gap-2.5 rounded-lg px-2.5 py-1.5 text-sm transition ${
              activeSection === 'admin'
                ? 'bg-emerald-500/15 text-emerald-200 font-medium ring-1 ring-emerald-500/30'
                : 'text-zinc-300 hover:bg-zinc-800/70 hover:text-zinc-100'
            }`}
          >
            <Shield
              className={`h-4 w-4 shrink-0 ${
                activeSection === 'admin' ? 'text-emerald-400' : 'text-zinc-400'
              }`}
            />
            <span className="truncate">Users &amp; Permissions</span>
          </button>
        )}
      </div>
    </div>
  );

  const isRootMenu = menu?.path === '';
  const isProtectedMount = !!menu?.isMount || isRootMenu;
  const isMenuReadOnly = readOnly || !!menu?.readOnly;

  return (
    <>
      {/* Desktop resizable sidebar */}
      <aside
        style={{ width: `${sidebarWidth}px` }}
        className="relative hidden lg:block shrink-0 h-full"
      >
        {sidebarContent}
        <div
          role="separator"
          aria-orientation="vertical"
          title="Drag to resize sidebar"
          onMouseDown={(e) => {
            e.preventDefault();
            dragStartRef.current = { x: e.clientX, w: sidebarWidth };
            setResizing(true);
          }}
          className={`absolute right-0 top-0 bottom-0 w-1.5 cursor-col-resize transition ${
            resizing ? 'bg-indigo-500/70' : 'hover:bg-indigo-500/45'
          }`}
        />
      </aside>

      {/* Mobile drawer */}
      {mobileOpen && (
        <div className="fixed inset-0 z-40 flex lg:hidden">
          <div
            className="fixed inset-0 bg-black/60 backdrop-blur-xs"
            onClick={onCloseMobile}
          />
          <aside className="relative z-10 w-72 max-w-[85vw] h-full shadow-2xl">
            {sidebarContent}
          </aside>
        </div>
      )}

      {/* Right-click Folder Context Menu */}
      {menu && (
        <div
          style={{ left: `${menu.x}px`, top: `${menu.y}px` }}
          onClick={(e) => e.stopPropagation()}
          onContextMenu={(e) => e.preventDefault()}
          className="fixed z-50 w-56 rounded-xl border border-zinc-700/90 bg-zinc-900/98 p-1.5 shadow-2xl backdrop-blur-md text-xs"
        >
          <div className="mb-1 border-b border-zinc-800 px-2.5 py-1.5">
            <p className="truncate font-semibold text-zinc-200">{menu.name}</p>
            <p className="truncate font-mono text-[10px] text-zinc-500">
              {menu.path ? `/${menu.path}` : '/'}
            </p>
          </div>

          <button
            type="button"
            onClick={() => runMenuAction(() => onSelectPath(menu.path))}
            className="flex w-full items-center gap-2.5 rounded-lg px-2.5 py-1.5 text-zinc-200 hover:bg-zinc-800"
          >
            <FolderOpen className="h-3.5 w-3.5 text-amber-400/80" />
            Open folder
          </button>

          {!(multiMount && isRootMenu) && (
            <>
              <button
                type="button"
                onClick={() => runMenuAction(() => folderActions.onBrowseRecursive(menu.path))}
                className="flex w-full items-center gap-2.5 rounded-lg px-2.5 py-1.5 text-zinc-200 hover:bg-zinc-800"
              >
                <Layers className="h-3.5 w-3.5 text-indigo-400" />
                Browse recursively
              </button>

              <button
                type="button"
                onClick={() => runMenuAction(() => folderActions.onShareFolder(menu.path))}
                className="flex w-full items-center gap-2.5 rounded-lg px-2.5 py-1.5 text-zinc-200 hover:bg-zinc-800"
              >
                <Link2 className="h-3.5 w-3.5 text-indigo-300" />
                Share folder...
              </button>

              {!isRootMenu && (
                menu.fromShortcut ? (
                  <>
                    <button
                      type="button"
                      onClick={() =>
                        runMenuAction(() => folderActions.onRenameShortcut(menu.path, menu.name))
                      }
                      className="flex w-full items-center gap-2.5 rounded-lg px-2.5 py-1.5 text-zinc-200 hover:bg-zinc-800"
                    >
                      <Pencil className="h-3.5 w-3.5 text-sky-400" />
                      Rename shortcut...
                    </button>
                    <button
                      type="button"
                      onClick={() =>
                        runMenuAction(() => folderActions.onRemoveShortcut(menu.path))
                      }
                      className="flex w-full items-center gap-2.5 rounded-lg px-2.5 py-1.5 text-red-300 hover:bg-red-500/15"
                    >
                      <BookmarkMinus className="h-3.5 w-3.5" />
                      Remove shortcut
                    </button>
                  </>
                ) : (
                  <button
                    type="button"
                    onClick={() =>
                      runMenuAction(() => folderActions.onToggleShortcut(menu.path, menu.name))
                    }
                    className="flex w-full items-center gap-2.5 rounded-lg px-2.5 py-1.5 text-zinc-200 hover:bg-zinc-800"
                  >
                    {shortcuts.some((s) => s.path === menu.path) ? (
                      <>
                        <BookmarkMinus className="h-3.5 w-3.5 text-amber-400" />
                        Remove shortcut
                      </>
                    ) : (
                      <>
                        <BookmarkPlus className="h-3.5 w-3.5 text-indigo-400" />
                        Create shortcut
                      </>
                    )}
                  </button>
                )
              )}
            </>
          )}

          {menu.isMount && !isRootMenu && (
            <>
              <div className="my-1 h-px bg-zinc-800" />
              <button
                type="button"
                onClick={() =>
                  runMenuAction(() => {
                    setExpanded((prev) => ({ ...prev, [menu.path]: true }));
                    void loadDir(menu.path);
                  })
                }
                className="flex w-full items-center gap-2.5 rounded-lg px-2.5 py-1.5 text-zinc-200 hover:bg-zinc-800"
              >
                <RefreshCw className="h-3.5 w-3.5 text-zinc-400" />
                Refresh mount folders
              </button>
              {isAdmin && (
                <button
                  type="button"
                  onClick={() =>
                    runMenuAction(() => folderActions.onRenameMountLabel(menu.path, menu.name))
                  }
                  className="flex w-full items-center gap-2.5 rounded-lg px-2.5 py-1.5 text-sky-200 hover:bg-zinc-800"
                >
                  <Pencil className="h-3.5 w-3.5 text-sky-400" />
                  Rename mount label...
                </button>
              )}
            </>
          )}

          {!isMenuReadOnly && !(multiMount && isRootMenu) && (
            <>
              <div className="my-1 h-px bg-zinc-800" />
              <button
                type="button"
                onClick={() => runMenuAction(() => folderActions.onCreateSubfolder(menu.path))}
                className="flex w-full items-center gap-2.5 rounded-lg px-2.5 py-1.5 text-zinc-200 hover:bg-zinc-800"
              >
                <FolderPlus className="h-3.5 w-3.5 text-emerald-400" />
                New subfolder...
              </button>

              {!isProtectedMount && (
                <>
                  <button
                    type="button"
                    onClick={() => runMenuAction(() => folderActions.onRenameFolder(menu.path))}
                    className="flex w-full items-center gap-2.5 rounded-lg px-2.5 py-1.5 text-zinc-200 hover:bg-zinc-800"
                  >
                    <Pencil className="h-3.5 w-3.5 text-sky-400" />
                    Rename folder...
                  </button>
                  <button
                    type="button"
                    onClick={() => runMenuAction(() => folderActions.onMoveFolder(menu.path))}
                    className="flex w-full items-center gap-2.5 rounded-lg px-2.5 py-1.5 text-zinc-200 hover:bg-zinc-800"
                  >
                    <FolderInput className="h-3.5 w-3.5 text-indigo-300" />
                    Move folder...
                  </button>
                </>
              )}
            </>
          )}

          {!(multiMount && isRootMenu) && (
            <>
              <div className="my-1 h-px bg-zinc-800" />
              <button
                type="button"
                onClick={() => runMenuAction(() => folderActions.onDuplicatesHere(menu.path))}
                className="flex w-full items-center gap-2.5 rounded-lg px-2.5 py-1.5 text-zinc-200 hover:bg-zinc-800"
              >
                <Copy className="h-3.5 w-3.5 text-amber-400" />
                Find duplicates here
              </button>
              <button
                type="button"
                onClick={() => runMenuAction(() => folderActions.onStatsHere(menu.path))}
                className="flex w-full items-center gap-2.5 rounded-lg px-2.5 py-1.5 text-zinc-200 hover:bg-zinc-800"
              >
                <PieChart className="h-3.5 w-3.5 text-indigo-400" />
                Storage stats here
              </button>
            </>
          )}

          {!isMenuReadOnly && !isProtectedMount && (
            <>
              <div className="my-1 h-px bg-zinc-800" />
              <button
                type="button"
                onClick={() => runMenuAction(() => folderActions.onDeleteFolder(menu.path))}
                className="flex w-full items-center gap-2.5 rounded-lg px-2.5 py-1.5 text-red-300 hover:bg-red-500/15 hover:text-red-200"
              >
                <Trash2 className="h-3.5 w-3.5" />
                {deleteMode === 'permanent' ? 'Delete folder permanently' : 'Move folder to Trash'}
              </button>
            </>
          )}
        </div>
      )}
    </>
  );
}
