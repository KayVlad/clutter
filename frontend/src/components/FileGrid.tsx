import { useEffect, useMemo, useRef, useState, type DragEvent, type MouseEvent } from 'react';
import {
  Archive,
  BookmarkMinus,
  BookmarkPlus,
  Check,
  CheckSquare,
  Copy,
  Download,
  ExternalLink,
  File,
  FileCode2,
  FileText,
  Film,
  Folder,
  FolderInput,
  FolderOpen,
  FolderPlus,
  HardDrive,
  Image as ImageIcon,
  Info,
  Layers,
  Link2,
  Lock,
  Music,
  Pencil,
  PieChart,
  Play,
  RotateCcw,
  RotateCw,
  Trash2,
  Upload,
  X,
} from 'lucide-react';
import { rawUrl, thumbUrl } from '../api/client';
import type { FileCategory, FileEntry, ViewMode } from '../types';
import { formatBytes, formatDate, formatDateTime, relativeDirFrom } from '../utils/format';

export interface GridContextActions {
  onRenameFile: (file: FileEntry) => void;
  onRotateFile: (file: FileEntry, dir: 'cw' | 'ccw') => void;
  onMoveFiles: (paths: string[]) => void;
  onDeleteFiles: (paths: string[]) => void;
  onShareFile: (file: FileEntry) => void;
  onShareFolder: (dirPath: string) => void;
  onToggleShortcut: (dirPath: string, defaultLabel?: string) => void;
  onCopyPath: (filePath: string) => void;
  onBrowseRecursive: (dirPath: string) => void;
  onCreateSubfolder: (parentPath: string) => void;
  onRenameFolder: (dirPath: string) => void;
  onRenameMountLabel: (mountId: string, currentLabel: string) => void;
  onMoveFolder: (dirPath: string) => void;
  onDeleteFolder: (dirPath: string) => void;
  onDuplicatesHere: (dirPath: string) => void;
  onStatsHere: (dirPath: string) => void;
}

interface FileGridProps {
  files: FileEntry[];
  currentPath: string;
  recursive: boolean;
  viewMode: ViewMode;
  loading: boolean;
  readOnly: boolean;
  isAdmin?: boolean;
  multiMount?: boolean;
  shortcutPaths?: Set<string>;
  notice?: string;
  hasMore?: boolean;
  loadingMore?: boolean;
  loadingAll?: boolean;
  scannedDirs?: number;
  currentDepth?: number;
  onLoadMore?: () => void;
  onLoadAll?: () => void;
  onCancelLoadAll?: () => void;
  selectMode: boolean;
  selectedPaths: Set<string>;
  highlightedPath: string | null;
  followPath: string | null;
  onToggleSelect: (path: string, shiftKey: boolean) => void;
  onSelectAll: () => void;
  onClearSelection: () => void;
  onOpenFile: (file: FileEntry) => void;
  onOpenFolder: (folderPath: string) => void;
  onBatchMove: () => void;
  onBatchRename: () => void;
  onBatchDelete: () => void;
  onDropUpload: (files: File[]) => void;
  contextActions: GridContextActions;
  deleteMode: 'trash' | 'permanent';
}

function CategoryIcon({
  category,
  className = 'h-8 w-8',
}: {
  category: FileCategory;
  className?: string;
}) {
  switch (category) {
    case 'folder':
      return <Folder className={`${className} text-amber-400`} />;
    case 'image':
      return <ImageIcon className={`${className} text-sky-400`} />;
    case 'video':
      return <Film className={`${className} text-purple-400`} />;
    case 'audio':
      return <Music className={`${className} text-emerald-400`} />;
    case 'pdf':
      return <FileText className={`${className} text-rose-400`} />;
    case 'archive':
      return <Archive className={`${className} text-amber-400`} />;
    case 'markdown':
      return <FileText className={`${className} text-indigo-400`} />;
    case 'text':
      return <FileCode2 className={`${className} text-amber-400`} />;
    default:
      return <File className={`${className} text-zinc-400`} />;
  }
}

function ThumbnailCardMedia({ file }: { file: FileEntry }) {
  const [failed, setFailed] = useState(false);

  if (file.isDir) {
    if (file.isMount) {
      return (
        <div className="flex h-full w-full flex-col items-center justify-center gap-2 bg-sky-500/5 p-4">
          <HardDrive className="h-11 w-11 text-sky-400/90 transition duration-200 group-hover:scale-105" />
          <div className="flex items-center gap-1">
            <span className="rounded bg-sky-500/15 px-1.5 py-0.5 text-[10px] font-mono uppercase tracking-wider text-sky-300">
              Mount
            </span>
            {file.readOnly && (
              <span className="flex items-center gap-0.5 rounded bg-amber-500/15 px-1.5 py-0.5 text-[10px] font-mono uppercase tracking-wider text-amber-300">
                <Lock className="h-2.5 w-2.5" />
                RO
              </span>
            )}
          </div>
        </div>
      );
    }
    return (
      <div className="flex h-full w-full flex-col items-center justify-center gap-2 bg-amber-500/5 p-4">
        <Folder className="h-11 w-11 text-amber-400/90 transition duration-200 group-hover:scale-105" />
        <span className="rounded bg-amber-500/15 px-1.5 py-0.5 text-[10px] font-mono uppercase tracking-wider text-amber-300">
          Folder
        </span>
      </div>
    );
  }

  if (file.hasThumb && !failed) {
    return (
      <div className="relative h-full w-full bg-zinc-900/90 flex items-center justify-center overflow-hidden">
        <img
          src={thumbUrl(file.path, file.modTime)}
          alt={file.name}
          loading="lazy"
          decoding="async"
          onError={() => setFailed(true)}
          className="h-full w-full object-cover transition duration-300 group-hover:scale-[1.03]"
        />
        {file.category === 'video' && (
          <div className="pointer-events-none absolute inset-0 flex items-center justify-center bg-black/20">
            <div className="flex h-10 w-10 items-center justify-center rounded-full bg-black/65 text-white ring-1 ring-white/25 backdrop-blur-xs">
              <Play className="h-4 w-4 fill-current ml-0.5" />
            </div>
          </div>
        )}
        {file.category === 'pdf' && (
          <span className="pointer-events-none absolute right-2 top-2 rounded bg-rose-600/90 px-1.5 py-0.5 text-[10px] font-semibold uppercase tracking-wider text-white shadow">
            PDF
          </span>
        )}
      </div>
    );
  }

  return (
    <div className="flex h-full w-full flex-col items-center justify-center gap-2 bg-zinc-900/70 p-4">
      <CategoryIcon category={file.category} className="h-9 w-9" />
      <span className="rounded bg-zinc-800 px-1.5 py-0.5 text-[10px] font-mono uppercase tracking-wider text-zinc-300">
        {file.ext || file.category}
      </span>
    </div>
  );
}

const GRID_GAP = 12;
const CARD_FOOTER_HEIGHT = 54;
const LIST_ROW_HEIGHT = 48;

export function FileGrid({
  files,
  currentPath,
  recursive,
  viewMode,
  loading,
  readOnly,
  isAdmin,
  multiMount,
  shortcutPaths,
  notice,
  hasMore,
  loadingMore,
  loadingAll,
  scannedDirs,
  currentDepth,
  onLoadMore,
  onLoadAll,
  onCancelLoadAll,
  selectMode,
  selectedPaths,
  highlightedPath,
  followPath,
  onToggleSelect,
  onSelectAll,
  onClearSelection,
  onOpenFile,
  onOpenFolder,
  onBatchMove,
  onBatchRename,
  onBatchDelete,
  onDropUpload,
  contextActions,
  deleteMode,
}: FileGridProps) {
  const scrollRef = useRef<HTMLDivElement>(null);
  const [viewport, setViewport] = useState({ width: 1024, height: 700 });
  const [scrollTop, setScrollTop] = useState(0);
  const [dragActive, setDragActive] = useState(false);
  const dragDepthRef = useRef(0);
  const [ctxMenu, setCtxMenu] = useState<{ file: FileEntry; x: number; y: number } | null>(null);

  useEffect(() => {
    if (!ctxMenu) return;
    const close = () => setCtxMenu(null);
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
  }, [ctxMenu]);

  function openItemMenu(e: MouseEvent, file: FileEntry) {
    e.preventDefault();
    e.stopPropagation();
    const menuWidth = 232;
    const menuHeight = 350;
    const x = Math.min(e.clientX, window.innerWidth - menuWidth - 8);
    const y = Math.min(e.clientY, window.innerHeight - menuHeight - 8);
    setCtxMenu({ file, x: Math.max(8, x), y: Math.max(8, y) });
  }

  function runMenu(fn: () => void) {
    setCtxMenu(null);
    fn();
  }

  const selectableFiles = useMemo(() => files.filter((f) => !f.isDir), [files]);
  const showCheckboxes = !readOnly && selectMode;
  const hasSelection = !readOnly && selectedPaths.size > 0;
  const allSelectableSelected =
    selectableFiles.length > 0 && selectedPaths.size >= selectableFiles.length;

  // Measure container width/height for virtualization
  useEffect(() => {
    const el = scrollRef.current;
    if (!el) return;
    const update = () => {
      setViewport({ width: el.clientWidth, height: el.clientHeight });
    };
    update();
    const ro = new ResizeObserver(update);
    ro.observe(el);
    return () => ro.disconnect();
  }, []);

  // Reset scroll to top when changing folder or view mode
  useEffect(() => {
    if (scrollRef.current) {
      scrollRef.current.scrollTop = 0;
      setScrollTop(0);
    }
  }, [currentPath, recursive, viewMode]);

  // Compute virtualized grid geometry
  const padX = viewport.width >= 640 ? 16 : 12;
  const innerWidth = Math.max(200, viewport.width - padX * 2);
  const cols = Math.max(2, Math.floor((innerWidth + GRID_GAP) / 185));
  const cardWidth = (innerWidth - GRID_GAP * (cols - 1)) / cols;
  const rowHeight = Math.round(cardWidth + CARD_FOOTER_HEIGHT + GRID_GAP);
  const totalGridRows = Math.ceil(files.length / cols);
  const totalGridHeight = totalGridRows * rowHeight + 96;

  // Follow the item currently active in ViewerModal!
  useEffect(() => {
    if (!followPath || !scrollRef.current) return;
    const idx = files.findIndex((f) => f.path === followPath);
    if (idx < 0) return;

    const el = scrollRef.current;
    let itemTop = 0;
    let itemHeight = LIST_ROW_HEIGHT;
    if (viewMode === 'grid') {
      const row = Math.floor(idx / cols);
      itemTop = row * rowHeight + 14;
      itemHeight = rowHeight;
    } else {
      itemTop = idx * LIST_ROW_HEIGHT + 56;
      itemHeight = LIST_ROW_HEIGHT;
    }

    const viewTop = el.scrollTop;
    const viewBottom = viewTop + el.clientHeight;
    if (itemTop < viewTop + 40 || itemTop + itemHeight > viewBottom - 40) {
      const targetScroll = Math.max(0, itemTop - el.clientHeight / 2 + itemHeight / 2);
      el.scrollTo({ top: targetScroll, behavior: 'smooth' });
    }
  }, [followPath, files, viewMode, cols, rowHeight]);

  function handleItemClick(e: MouseEvent, file: FileEntry) {
    if (file.isDir) {
      onOpenFolder(file.path);
      return;
    }
    if (showCheckboxes) {
      e.preventDefault();
      onToggleSelect(file.path, e.shiftKey);
      return;
    }
    onOpenFile(file);
  }

  function isInternalDrag(e: DragEvent) {
    return e.dataTransfer.types.includes('application/x-clutter-paths');
  }

  function handleItemDragStart(e: DragEvent, file: FileEntry) {
    if (readOnly || file.isDir) return;
    const paths =
      selectedPaths.size > 0 && selectedPaths.has(file.path)
        ? Array.from(selectedPaths)
        : [file.path];
    e.dataTransfer.setData('application/x-clutter-paths', JSON.stringify(paths));
    e.dataTransfer.effectAllowed = 'move';
  }

  const canDropUploadHere = !readOnly && !(multiMount && currentPath === '');

  function handleDragEnter(e: DragEvent) {
    if (!canDropUploadHere || isInternalDrag(e) || !e.dataTransfer.types.includes('Files')) return;
    e.preventDefault();
    dragDepthRef.current += 1;
    setDragActive(true);
  }

  function handleDragOver(e: DragEvent) {
    if (!canDropUploadHere || isInternalDrag(e) || !e.dataTransfer.types.includes('Files')) return;
    e.preventDefault();
  }

  function handleDragLeave(e: DragEvent) {
    if (!canDropUploadHere || isInternalDrag(e)) return;
    e.preventDefault();
    dragDepthRef.current = Math.max(0, dragDepthRef.current - 1);
    if (dragDepthRef.current === 0) setDragActive(false);
  }

  function handleDrop(e: DragEvent) {
    if (!canDropUploadHere || isInternalDrag(e)) return;
    e.preventDefault();
    dragDepthRef.current = 0;
    setDragActive(false);
    const dropped = Array.from(e.dataTransfer.files || []);
    if (dropped.length > 0) {
      onDropUpload(dropped);
    }
  }

  const overscanRows = 3;
  const startGridRow = Math.max(0, Math.floor(scrollTop / rowHeight) - overscanRows);
  const endGridRow = Math.min(
    totalGridRows,
    Math.ceil((scrollTop + viewport.height) / rowHeight) + overscanRows
  );
  const visibleGridItems = files.slice(startGridRow * cols, endGridRow * cols);

  const totalListHeight = files.length * LIST_ROW_HEIGHT;
  const startListIdx = Math.max(0, Math.floor(scrollTop / LIST_ROW_HEIGHT) - 8);
  const endListIdx = Math.min(
    files.length,
    Math.ceil((scrollTop + viewport.height) / LIST_ROW_HEIGHT) + 8
  );
  const visibleListItems = files.slice(startListIdx, endListIdx);

  // Dynamic responsive grid template for list view so path & name never waste space
  const listColsClass = showCheckboxes
    ? recursive
      ? 'grid-cols-[36px_minmax(180px,2fr)_84px] sm:grid-cols-[36px_minmax(180px,2fr)_minmax(140px,1.4fr)_68px_84px] lg:grid-cols-[36px_minmax(220px,2fr)_minmax(180px,1.5fr)_68px_88px_116px]'
      : 'grid-cols-[36px_minmax(180px,1fr)_84px] sm:grid-cols-[36px_minmax(200px,1fr)_72px_88px] lg:grid-cols-[36px_minmax(240px,1fr)_72px_92px_118px]'
    : recursive
      ? 'grid-cols-[minmax(180px,2fr)_84px] sm:grid-cols-[minmax(180px,2fr)_minmax(140px,1.4fr)_68px_84px] lg:grid-cols-[minmax(220px,2fr)_minmax(180px,1.5fr)_68px_88px_116px]'
      : 'grid-cols-[minmax(180px,1fr)_84px] sm:grid-cols-[minmax(200px,1fr)_72px_88px] lg:grid-cols-[minmax(240px,1fr)_72px_92px_118px]';

  return (
    <div
      ref={scrollRef}
      onScroll={(e) => {
        const el = e.currentTarget;
        setScrollTop(el.scrollTop);
        if (ctxMenu) setCtxMenu(null);
        // Auto-load next BFS layer page when scrolling near the bottom
        if (
          hasMore &&
          !loadingMore &&
          onLoadMore &&
          el.scrollHeight - el.scrollTop - el.clientHeight < 420
        ) {
          onLoadMore();
        }
      }}
      onDragEnter={handleDragEnter}
      onDragOver={handleDragOver}
      onDragLeave={handleDragLeave}
      onDrop={handleDrop}
      className="relative flex-1 overflow-y-auto"
    >
      {/* Drag-and-drop upload overlay */}
      {dragActive && !readOnly && (
        <div className="pointer-events-none fixed inset-0 z-40 flex items-center justify-center bg-indigo-950/60 backdrop-blur-xs">
          <div className="flex flex-col items-center gap-3 rounded-2xl border-2 border-dashed border-indigo-400 bg-zinc-900/95 px-10 py-8 shadow-2xl">
            <Upload className="h-10 w-10 text-indigo-400" />
            <p className="text-sm font-semibold text-zinc-100">
              Drop files to upload to {currentPath ? `/${currentPath}` : '/'}
            </p>
          </div>
        </div>
      )}

      {notice && (
        <div className="mx-3 mt-3 sm:mx-4 flex items-center gap-2 rounded-xl border border-sky-500/30 bg-sky-500/10 px-3 py-2 text-xs text-sky-200">
          <Info className="h-4 w-4 shrink-0 text-sky-400" />
          <span>{notice}</span>
        </div>
      )}

      {loading && files.length === 0 ? (
        <div className="flex h-full items-center justify-center text-sm text-zinc-500">
          Loading items...
        </div>
      ) : !loading && files.length === 0 ? (
        <div className="flex h-full flex-col items-center justify-center gap-2 p-8 text-center">
          <p className="text-sm font-medium text-zinc-300">No items match your current view</p>
          <p className="max-w-sm text-xs text-zinc-500">
            Try toggling more type filters above, turning on Recursive, or dragging files here to upload.
          </p>
        </div>
      ) : viewMode === 'grid' ? (
        <div>
          {/* Top Select All bar in Grid view when Select Mode is active */}
          {showCheckboxes && (
            <div className="sticky top-0 z-20 flex items-center justify-between border-b border-zinc-800/80 bg-zinc-950/95 px-4 py-2 text-xs backdrop-blur-md">
              <button
                type="button"
                onClick={() => (allSelectableSelected ? onClearSelection() : onSelectAll())}
                className="flex items-center gap-2 text-zinc-200 hover:text-white"
              >
                <span
                  className={`flex h-4.5 w-4.5 items-center justify-center rounded border transition ${
                    allSelectableSelected
                      ? 'border-indigo-400 bg-indigo-600 text-white'
                      : 'border-zinc-600 bg-zinc-900 text-transparent'
                  }`}
                >
                  <Check className="h-3 w-3" />
                </span>
                <span>
                  {allSelectableSelected
                    ? `Deselect all (${selectableFiles.length} files)`
                    : `Select all (${selectableFiles.length} files)`}
                </span>
              </button>
              <span className="text-zinc-500">Shift+Click for range select</span>
            </div>
          )}

          <div
            style={{
              height: `${totalGridHeight}px`,
              paddingLeft: `${padX}px`,
              paddingRight: `${padX}px`,
              paddingTop: '14px',
              position: 'relative',
            }}
          >
            <div
              style={{
                transform: `translateY(${startGridRow * rowHeight}px)`,
                display: 'grid',
                gridTemplateColumns: `repeat(${cols}, minmax(0, 1fr))`,
                gap: `${GRID_GAP}px`,
              }}
            >
              {visibleGridItems.map((file) => {
                const isSelected = !file.isDir && selectedPaths.has(file.path);
                const isHighlighted = highlightedPath === file.path;
                const relSubdir = recursive ? relativeDirFrom(file.dir, currentPath) : '';

                return (
                  <div
                    key={file.path}
                    draggable={!readOnly && !file.isDir}
                    onDragStart={(e) => handleItemDragStart(e, file)}
                    onContextMenu={(e) => openItemMenu(e, file)}
                    onClick={(e) => handleItemClick(e, file)}
                    style={{ height: `${rowHeight - GRID_GAP}px` }}
                    className={`group relative flex flex-col overflow-hidden rounded-xl border cursor-pointer transition ${
                      isSelected
                        ? 'border-indigo-500 bg-indigo-500/15 ring-1 ring-indigo-500/60'
                        : ctxMenu?.file.path === file.path
                          ? 'border-indigo-400 bg-zinc-900 ring-1 ring-indigo-400/70'
                          : isHighlighted
                            ? 'border-indigo-400 bg-indigo-500/10 ring-2 ring-indigo-400/70 shadow-lg shadow-indigo-950/50'
                            : 'border-zinc-800/80 bg-zinc-900/50 hover:border-zinc-700 hover:bg-zinc-900'
                    }`}
                  >
                    {/* Checkbox ONLY shown when Select Mode is ON (and only for files) */}
                    {showCheckboxes && !file.isDir && (
                      <button
                        type="button"
                        aria-label="Select file"
                        onClick={(e) => {
                          e.stopPropagation();
                          onToggleSelect(file.path, e.shiftKey);
                        }}
                        className={`absolute left-2 top-2 z-10 flex h-6 w-6 items-center justify-center rounded-md border transition ${
                          isSelected
                            ? 'border-indigo-400 bg-indigo-600 text-white'
                            : 'border-zinc-300/80 bg-black/60 text-transparent hover:border-white'
                        }`}
                      >
                        <Check className="h-3.5 w-3.5" />
                      </button>
                    )}

                    <div className="flex-1 w-full overflow-hidden">
                      <ThumbnailCardMedia file={file} />
                    </div>

                    <div
                      style={{ height: `${CARD_FOOTER_HEIGHT}px` }}
                      className="flex shrink-0 flex-col justify-center gap-0.5 px-2.5 py-1.5"
                    >
                      <p
                        title={`/${file.path}`}
                        className="truncate text-xs font-medium text-zinc-200"
                      >
                        {file.name}
                      </p>
                      <div className="flex items-center justify-between gap-1 text-[10px] text-zinc-500">
                        {relSubdir ? (
                          <span
                            title={`/${file.dir}`}
                            className="truncate rounded bg-zinc-800/90 px-1.5 py-0.5 font-mono text-zinc-400"
                          >
                            {relSubdir}
                          </span>
                        ) : (
                          <span title={file.isMount ? 'Mounted volume' : file.isDir ? 'Folder' : formatBytes(file.size)}>
                            {file.isMount ? (file.readOnly ? 'Read-only mount' : 'Mount') : file.isDir ? 'Folder' : formatBytes(file.size)}
                          </span>
                        )}
                        <span
                          title={file.mime}
                          className="shrink-0 uppercase"
                        >
                          {file.isMount ? (file.readOnly ? 'RO' : 'VOL') : file.isDir ? 'DIR' : file.ext || file.category}
                        </span>
                      </div>
                    </div>
                  </div>
                );
              })}
            </div>
          </div>
        </div>
      ) : (
        <div className="p-3 sm:p-4 pb-24">
          <div className="overflow-hidden rounded-xl border border-zinc-800/90 bg-zinc-900/40">
            {/* List Header (with Select All checkbox at top-left when Select Mode is ON) */}
            <div
              className={`grid ${listColsClass} items-center border-b border-zinc-800 bg-zinc-900/90 px-3 py-2.5 text-[11px] font-semibold uppercase tracking-wider text-zinc-400`}
            >
              {showCheckboxes && (
                <div>
                  <button
                    type="button"
                    title={allSelectableSelected ? 'Deselect all files' : 'Select all files'}
                    onClick={() => (allSelectableSelected ? onClearSelection() : onSelectAll())}
                    className={`flex h-4.5 w-4.5 items-center justify-center rounded border transition ${
                      allSelectableSelected
                        ? 'border-indigo-400 bg-indigo-600 text-white'
                        : 'border-zinc-500 bg-zinc-950 text-transparent hover:border-zinc-300'
                    }`}
                  >
                    <Check className="h-3 w-3" />
                  </button>
                </div>
              )}
              <div>Name</div>
              {recursive && <div className="hidden sm:block">Path</div>}
              <div className="hidden sm:block">Type</div>
              <div className="text-right">Size</div>
              <div className="hidden lg:block text-right">Modified</div>
            </div>

            <div style={{ height: `${totalListHeight}px`, position: 'relative' }}>
              <div
                style={{
                  transform: `translateY(${startListIdx * LIST_ROW_HEIGHT}px)`,
                }}
                className="divide-y divide-zinc-800/60"
              >
                {visibleListItems.map((file) => {
                  const isSelected = !file.isDir && selectedPaths.has(file.path);
                  const isHighlighted = highlightedPath === file.path;
                  const relSubdir = recursive ? relativeDirFrom(file.dir, currentPath) : '';

                  return (
                    <div
                      key={file.path}
                      draggable={!readOnly && !file.isDir}
                      onDragStart={(e) => handleItemDragStart(e, file)}
                      onContextMenu={(e) => openItemMenu(e, file)}
                      style={{ height: `${LIST_ROW_HEIGHT}px` }}
                      onClick={(e) => handleItemClick(e, file)}
                      className={`grid ${listColsClass} items-center px-3 text-xs cursor-pointer transition ${
                        isSelected
                          ? 'bg-indigo-500/15 text-zinc-100'
                          : ctxMenu?.file.path === file.path
                            ? 'bg-zinc-800/80 text-white ring-1 ring-inset ring-indigo-400/60'
                            : isHighlighted
                              ? 'bg-indigo-500/15 text-white ring-1 ring-inset ring-indigo-400/70'
                              : 'hover:bg-zinc-800/50 text-zinc-200'
                      }`}
                    >
                      {showCheckboxes && (
                        <div>
                          {!file.isDir && (
                            <button
                              type="button"
                              onClick={(e) => {
                                e.stopPropagation();
                                onToggleSelect(file.path, e.shiftKey);
                              }}
                              className={`flex h-4.5 w-4.5 items-center justify-center rounded border transition ${
                                isSelected
                                  ? 'border-indigo-400 bg-indigo-600 text-white'
                                  : 'border-zinc-600 bg-zinc-900 text-transparent hover:border-zinc-400'
                              }`}
                            >
                              <Check className="h-3 w-3" />
                            </button>
                          )}
                        </div>
                      )}

                      <div className="flex items-center gap-2.5 min-w-0 pr-3" title={`/${file.path}`}>
                        <div className="flex h-8 w-8 shrink-0 items-center justify-center overflow-hidden rounded bg-zinc-800">
                          {file.isMount ? (
                            <HardDrive className="h-4 w-4 text-sky-400" />
                          ) : file.hasThumb ? (
                            <img
                              src={thumbUrl(file.path, file.modTime)}
                              alt=""
                              loading="lazy"
                              className="h-full w-full object-cover"
                            />
                          ) : (
                            <CategoryIcon category={file.category} className="h-4 w-4" />
                          )}
                        </div>
                        <span title={file.name} className="truncate font-medium">
                          {file.name}
                        </span>
                      </div>

                      {recursive && (
                        <div
                          title={file.dir ? `/${file.dir}` : '/'}
                          className="hidden sm:block truncate pr-3 font-mono text-zinc-400"
                        >
                          {relSubdir ? relSubdir : './'}
                        </div>
                      )}

                      <div
                        title={file.mime}
                        className="hidden sm:block truncate uppercase text-zinc-400"
                      >
                        {file.isMount ? (file.readOnly ? 'MOUNT RO' : 'MOUNT') : file.isDir ? 'DIR' : file.ext || file.category}
                      </div>

                      <div
                        title={file.isDir ? 'Folder' : `${file.size.toLocaleString()} bytes`}
                        className="text-right font-mono text-zinc-400"
                      >
                        {file.isDir ? '—' : formatBytes(file.size)}
                      </div>

                      <div
                        title={formatDateTime(file.modTime)}
                        className="hidden lg:block text-right text-zinc-500"
                      >
                        {formatDate(file.modTime)}
                      </div>
                    </div>
                  );
                })}
              </div>
            </div>
          </div>
        </div>
      )}

      {hasMore && (
        <div className="mx-3 mb-6 mt-2 sm:mx-4 flex flex-wrap items-center justify-between gap-2 rounded-xl border border-zinc-800 bg-zinc-900/75 px-4 py-2.5 text-xs">
          <span className="text-zinc-400">
            Showing <strong className="text-zinc-200">{files.length}</strong> items (layer{' '}
            {currentDepth ?? 0} · {scannedDirs ?? 0} folders scanned) — more available
          </span>
          <div className="flex items-center gap-2">
            {loadingAll ? (
              <button
                type="button"
                onClick={onCancelLoadAll}
                className="rounded-lg border border-amber-500/40 bg-amber-500/15 px-3 py-1.5 font-medium text-amber-200 hover:bg-amber-500/25"
              >
                Stop loading all
              </button>
            ) : (
              <>
                <button
                  type="button"
                  disabled={loadingMore}
                  onClick={onLoadMore}
                  className="rounded-lg bg-indigo-600 px-3 py-1.5 font-medium text-white hover:bg-indigo-500 disabled:opacity-50"
                >
                  {loadingMore ? 'Loading next layer...' : 'Load more'}
                </button>
                <button
                  type="button"
                  disabled={loadingMore}
                  onClick={onLoadAll}
                  className="rounded-lg border border-zinc-700 bg-zinc-800 px-3 py-1.5 font-medium text-zinc-200 hover:bg-zinc-700 disabled:opacity-50"
                >
                  Load all
                </button>
              </>
            )}
          </div>
        </div>
      )}

      {/* Floating Batch Action Bar */}
      {hasSelection && (
        <div className="fixed bottom-4 left-1/2 z-30 flex -translate-x-1/2 flex-wrap items-center justify-center gap-2 rounded-2xl border border-zinc-700/90 bg-zinc-900/95 px-4 py-2.5 shadow-2xl backdrop-blur-md max-w-[95vw]">
          <span className="text-xs font-semibold text-zinc-100">
            {selectedPaths.size} selected
          </span>
          <div className="h-4 w-px bg-zinc-700" />
          <button
            type="button"
            onClick={onSelectAll}
            className="rounded-lg px-2 py-1 text-xs text-zinc-300 hover:bg-zinc-800 hover:text-white"
          >
            All ({selectableFiles.length})
          </button>
          <button
            type="button"
            onClick={onBatchRename}
            className="flex items-center gap-1.5 rounded-lg border border-zinc-700 bg-zinc-800 px-3 py-1.5 text-xs font-medium text-zinc-100 hover:bg-zinc-700"
          >
            <Pencil className="h-3.5 w-3.5 text-indigo-400" />
            Rename
          </button>
          <button
            type="button"
            onClick={onBatchMove}
            className="flex items-center gap-1.5 rounded-lg bg-indigo-600 px-3 py-1.5 text-xs font-medium text-white hover:bg-indigo-500"
          >
            <FolderInput className="h-3.5 w-3.5" />
            Move
          </button>
          <button
            type="button"
            onClick={onBatchDelete}
            className="flex items-center gap-1.5 rounded-lg bg-red-600/90 px-3 py-1.5 text-xs font-medium text-white hover:bg-red-500"
          >
            <Trash2 className="h-3.5 w-3.5" />
            {deleteMode === 'permanent' ? 'Delete' : 'Trash'}
          </button>
          <button
            type="button"
            onClick={onClearSelection}
            title="Clear selection"
            className="rounded-lg p-1.5 text-zinc-400 hover:bg-zinc-800 hover:text-zinc-100"
          >
            <X className="h-4 w-4" />
          </button>
        </div>
      )}

      {/* Right-click context menu for Grid & List items (files & folders) */}
      {ctxMenu && (() => {
        const f = ctxMenu.file;
        const isMultiBatch = !f.isDir && selectedPaths.size > 1 && selectedPaths.has(f.path);
        const batchPaths = isMultiBatch ? Array.from(selectedPaths) : [f.path];

        return (
          <div
            style={{ left: `${ctxMenu.x}px`, top: `${ctxMenu.y}px` }}
            onClick={(e) => e.stopPropagation()}
            onContextMenu={(e) => e.preventDefault()}
            className="fixed z-50 w-58 rounded-xl border border-zinc-700/90 bg-zinc-900/98 p-1.5 shadow-2xl backdrop-blur-md text-xs"
          >
            <div className="mb-1 border-b border-zinc-800 px-2.5 py-1.5">
              <p title={f.name} className="truncate font-semibold text-zinc-200">
                {isMultiBatch ? `${batchPaths.length} files selected` : f.name}
              </p>
              <p title={`/${f.path}`} className="truncate font-mono text-[10px] text-zinc-500">
                /{f.path}
              </p>
            </div>

            {f.isDir ? (
              <>
                <button
                  type="button"
                  onClick={() => runMenu(() => onOpenFolder(f.path))}
                  className="flex w-full items-center gap-2.5 rounded-lg px-2.5 py-1.5 text-zinc-200 hover:bg-zinc-800"
                >
                  <FolderOpen className="h-3.5 w-3.5 text-amber-400/80" />
                  Open folder
                </button>
                <button
                  type="button"
                  onClick={() => runMenu(() => contextActions.onBrowseRecursive(f.path))}
                  className="flex w-full items-center gap-2.5 rounded-lg px-2.5 py-1.5 text-zinc-200 hover:bg-zinc-800"
                >
                  <Layers className="h-3.5 w-3.5 text-indigo-400" />
                  Browse recursively
                </button>
                <button
                  type="button"
                  onClick={() => runMenu(() => contextActions.onShareFolder(f.path))}
                  className="flex w-full items-center gap-2.5 rounded-lg px-2.5 py-1.5 text-zinc-200 hover:bg-zinc-800"
                >
                  <Link2 className="h-3.5 w-3.5 text-indigo-300" />
                  Share folder...
                </button>
                <button
                  type="button"
                  onClick={() =>
                    runMenu(() => contextActions.onToggleShortcut(f.path, f.name))
                  }
                  className="flex w-full items-center gap-2.5 rounded-lg px-2.5 py-1.5 text-zinc-200 hover:bg-zinc-800"
                >
                  {shortcutPaths?.has(f.path) ? (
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

                {isAdmin && f.isMount && (
                  <>
                    <div className="my-1 h-px bg-zinc-800" />
                    <button
                      type="button"
                      onClick={() =>
                        runMenu(() => contextActions.onRenameMountLabel(f.path, f.name))
                      }
                      className="flex w-full items-center gap-2.5 rounded-lg px-2.5 py-1.5 text-sky-200 hover:bg-zinc-800"
                    >
                      <Pencil className="h-3.5 w-3.5 text-sky-400" />
                      Rename mount label...
                    </button>
                  </>
                )}

                {!readOnly && !f.readOnly && (
                  <>
                    <div className="my-1 h-px bg-zinc-800" />
                    <button
                      type="button"
                      onClick={() => runMenu(() => contextActions.onCreateSubfolder(f.path))}
                      className="flex w-full items-center gap-2.5 rounded-lg px-2.5 py-1.5 text-zinc-200 hover:bg-zinc-800"
                    >
                      <FolderPlus className="h-3.5 w-3.5 text-emerald-400" />
                      New subfolder...
                    </button>
                    {!f.isMount && (
                      <>
                        <button
                          type="button"
                          onClick={() => runMenu(() => contextActions.onRenameFolder(f.path))}
                          className="flex w-full items-center gap-2.5 rounded-lg px-2.5 py-1.5 text-zinc-200 hover:bg-zinc-800"
                        >
                          <Pencil className="h-3.5 w-3.5 text-sky-400" />
                          Rename folder...
                        </button>
                        <button
                          type="button"
                          onClick={() => runMenu(() => contextActions.onMoveFolder(f.path))}
                          className="flex w-full items-center gap-2.5 rounded-lg px-2.5 py-1.5 text-zinc-200 hover:bg-zinc-800"
                        >
                          <FolderInput className="h-3.5 w-3.5 text-indigo-300" />
                          Move folder...
                        </button>
                      </>
                    )}
                  </>
                )}

                <div className="my-1 h-px bg-zinc-800" />
                <button
                  type="button"
                  onClick={() => runMenu(() => contextActions.onDuplicatesHere(f.path))}
                  className="flex w-full items-center gap-2.5 rounded-lg px-2.5 py-1.5 text-zinc-200 hover:bg-zinc-800"
                >
                  <Copy className="h-3.5 w-3.5 text-amber-400" />
                  Find duplicates here
                </button>
                <button
                  type="button"
                  onClick={() => runMenu(() => contextActions.onStatsHere(f.path))}
                  className="flex w-full items-center gap-2.5 rounded-lg px-2.5 py-1.5 text-zinc-200 hover:bg-zinc-800"
                >
                  <PieChart className="h-3.5 w-3.5 text-indigo-400" />
                  Storage stats here
                </button>

                {!readOnly && !f.readOnly && !f.isMount && (
                  <>
                    <div className="my-1 h-px bg-zinc-800" />
                    <button
                      type="button"
                      onClick={() => runMenu(() => contextActions.onDeleteFolder(f.path))}
                      className="flex w-full items-center gap-2.5 rounded-lg px-2.5 py-1.5 text-red-300 hover:bg-red-500/15 hover:text-red-200"
                    >
                      <Trash2 className="h-3.5 w-3.5" />
                      {deleteMode === 'permanent'
                        ? 'Delete folder permanently'
                        : 'Move folder to Trash'}
                    </button>
                  </>
                )}
              </>
            ) : (
              <>
                {!isMultiBatch && (
                  <>
                    <button
                      type="button"
                      onClick={() => runMenu(() => onOpenFile(f))}
                      className="flex w-full items-center gap-2.5 rounded-lg px-2.5 py-1.5 text-zinc-200 hover:bg-zinc-800"
                    >
                      <ExternalLink className="h-3.5 w-3.5 text-indigo-400" />
                      Open preview
                    </button>
                    <a
                      href={rawUrl(f.path, f.modTime, true)}
                      onClick={() => setCtxMenu(null)}
                      className="flex w-full items-center gap-2.5 rounded-lg px-2.5 py-1.5 text-zinc-200 hover:bg-zinc-800"
                    >
                      <Download className="h-3.5 w-3.5 text-zinc-400" />
                      Download
                    </a>
                    <button
                      type="button"
                      onClick={() => runMenu(() => contextActions.onShareFile(f))}
                      className="flex w-full items-center gap-2.5 rounded-lg px-2.5 py-1.5 text-zinc-200 hover:bg-zinc-800"
                    >
                      <Link2 className="h-3.5 w-3.5 text-indigo-300" />
                      Share link...
                    </button>
                    <button
                      type="button"
                      onClick={() => runMenu(() => contextActions.onCopyPath(f.path))}
                      className="flex w-full items-center gap-2.5 rounded-lg px-2.5 py-1.5 text-zinc-200 hover:bg-zinc-800"
                    >
                      <Copy className="h-3.5 w-3.5 text-zinc-400" />
                      Copy path
                    </button>
                  </>
                )}

                {!readOnly && (
                  <>
                    <div className="my-1 h-px bg-zinc-800" />
                    {isMultiBatch ? (
                      <button
                        type="button"
                        onClick={() => runMenu(() => onBatchRename())}
                        className="flex w-full items-center gap-2.5 rounded-lg px-2.5 py-1.5 text-zinc-200 hover:bg-zinc-800"
                      >
                        <Pencil className="h-3.5 w-3.5 text-sky-400" />
                        Bulk rename ({batchPaths.length})...
                      </button>
                    ) : (
                      <>
                        <button
                          type="button"
                          onClick={() => runMenu(() => contextActions.onRenameFile(f))}
                          className="flex w-full items-center gap-2.5 rounded-lg px-2.5 py-1.5 text-zinc-200 hover:bg-zinc-800"
                        >
                          <Pencil className="h-3.5 w-3.5 text-sky-400" />
                          Rename...
                        </button>
                        {f.rotatable && (
                          <>
                            <button
                              type="button"
                              onClick={() => runMenu(() => contextActions.onRotateFile(f, 'ccw'))}
                              className="flex w-full items-center gap-2.5 rounded-lg px-2.5 py-1.5 text-zinc-200 hover:bg-zinc-800"
                            >
                              <RotateCcw className="h-3.5 w-3.5 text-sky-400" />
                              Rotate 90° left
                            </button>
                            <button
                              type="button"
                              onClick={() => runMenu(() => contextActions.onRotateFile(f, 'cw'))}
                              className="flex w-full items-center gap-2.5 rounded-lg px-2.5 py-1.5 text-zinc-200 hover:bg-zinc-800"
                            >
                              <RotateCw className="h-3.5 w-3.5 text-sky-400" />
                              Rotate 90° right
                            </button>
                          </>
                        )}
                      </>
                    )}

                    <button
                      type="button"
                      onClick={() => runMenu(() => contextActions.onMoveFiles(batchPaths))}
                      className="flex w-full items-center gap-2.5 rounded-lg px-2.5 py-1.5 text-zinc-200 hover:bg-zinc-800"
                    >
                      <FolderInput className="h-3.5 w-3.5 text-emerald-400" />
                      {isMultiBatch ? `Move ${batchPaths.length} files...` : 'Move to folder...'}
                    </button>

                    {showCheckboxes && !isMultiBatch && (
                      <button
                        type="button"
                        onClick={() => runMenu(() => onToggleSelect(f.path, false))}
                        className="flex w-full items-center gap-2.5 rounded-lg px-2.5 py-1.5 text-zinc-200 hover:bg-zinc-800"
                      >
                        <CheckSquare className="h-3.5 w-3.5 text-indigo-400" />
                        {selectedPaths.has(f.path) ? 'Deselect' : 'Select'}
                      </button>
                    )}

                    <div className="my-1 h-px bg-zinc-800" />
                    <button
                      type="button"
                      onClick={() => runMenu(() => contextActions.onDeleteFiles(batchPaths))}
                      className="flex w-full items-center gap-2.5 rounded-lg px-2.5 py-1.5 text-red-300 hover:bg-red-500/15 hover:text-red-200"
                    >
                      <Trash2 className="h-3.5 w-3.5" />
                      {deleteMode === 'permanent'
                        ? isMultiBatch
                          ? `Delete ${batchPaths.length} files`
                          : 'Delete permanently'
                        : isMultiBatch
                          ? `Trash ${batchPaths.length} files`
                          : 'Move to Trash'}
                    </button>
                  </>
                )}
              </>
            )}
          </div>
        );
      })()}
    </div>
  );
}
