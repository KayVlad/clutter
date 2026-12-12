import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { api, ApiError, setUnauthorizedHandler } from './api/client';
import { AdminUsersView } from './components/AdminUsersView';
import { BulkRenameModal } from './components/BulkRenameModal';
import { DuplicatesView } from './components/DuplicatesView';
import { FileGrid } from './components/FileGrid';
import { LoginView } from './components/LoginView';
import { MoveModal } from './components/MoveModal';
import { ShareModal } from './components/ShareModal';
import { SidebarTree, type SidebarSection } from './components/SidebarTree';
import { StorageStatsView } from './components/StorageStatsView';
import { Toolbar } from './components/Toolbar';
import { TrashView } from './components/TrashView';
import { ViewerModal } from './components/ViewerModal';
import { formatBytes } from './utils/format';
import {
  ALL_FILTER_BUCKETS,
  type AppConfig,
  type AuthState,
  type FileEntry,
  type FilterBucket,
  type FilterType,
  type ShortcutItem,
  type SortBy,
  type SortOrder,
  type ViewMode,
} from './types';

const EMPTY_COUNTS: Record<FilterType, number> = {
  all: 0,
  folder: 0,
  image: 0,
  video: 0,
  audio: 0,
  doc: 0,
  other: 0,
};

export default function App() {
  const [auth, setAuth] = useState<AuthState | null>(null);
  const [config, setConfig] = useState<AppConfig>({
    deleteMode: 'trash',
    showHidden: false,
    readOnly: false,
    isAdmin: false,
    authEnabled: false,
    hasFfmpeg: false,
    hasPdftoppm: false,
    trashRetentionDays: 30,
    trashCount: 0,
  });

  // Navigation & filter state
  const [activeSection, setActiveSection] = useState<SidebarSection>('files');
  const [trashCount, setTrashCount] = useState(0);
  const [currentPath, setCurrentPath] = useState('');
  const [recursive, setRecursive] = useState(false);
  const [selectedTypes, setSelectedTypes] = useState<FilterBucket[]>([...ALL_FILTER_BUCKETS]);
  const [search, setSearch] = useState('');
  const [debouncedSearch, setDebouncedSearch] = useState('');
  const [sortBy, setSortBy] = useState<SortBy>('name');
  const [sortOrder, setSortOrder] = useState<SortOrder>('asc');
  const [shuffleSeed, setShuffleSeed] = useState(() => Date.now());
  const [viewMode, setViewMode] = useState<ViewMode>('grid');

  // Data state
  const [shortcuts, setShortcuts] = useState<ShortcutItem[]>([]);
  const [files, setFiles] = useState<FileEntry[]>([]);
  const [listNotice, setListNotice] = useState('');
  const [counts, setCounts] = useState<Record<FilterType, number>>(EMPTY_COUNTS);
  const [loadingFiles, setLoadingFiles] = useState(false);
  const [nextCursor, setNextCursor] = useState('');
  const [hasMore, setHasMore] = useState(false);
  const [pagedRecursive, setPagedRecursive] = useState(false);
  const [scannedDirs, setScannedDirs] = useState(0);
  const [currentDepth, setCurrentDepth] = useState(0);
  const [loadingMore, setLoadingMore] = useState(false);
  const [loadingAll, setLoadingAll] = useState(false);
  const loadAllStopRef = useRef(false);
  const fetchGenRef = useRef(0);
  const [uploading, setUploading] = useState(false);
  const [uploadState, setUploadState] = useState<{
    fileIndex: number;
    totalFiles: number;
    filename: string;
    uploadedBytes: number;
    totalBytes: number;
    resumed: boolean;
  } | null>(null);
  const uploadAbortRef = useRef<AbortController | null>(null);
  const [treeRefresh, setTreeRefresh] = useState(0);

  // Selection / Batch state
  const [selectMode, setSelectMode] = useState(false);
  const [selectedPaths, setSelectedPaths] = useState<Set<string>>(new Set());
  const lastSelectedIdxRef = useRef<number | null>(null);
  const uploadInputRef = useRef<HTMLInputElement>(null);

  // Viewer + Grid follow/highlight state
  const [mobileMenuOpen, setMobileMenuOpen] = useState(false);
  const [viewerIndex, setViewerIndex] = useState<number | null>(null);
  const [lastViewedPath, setLastViewedPath] = useState<string | null>(null);
  const [standalonePreview, setStandalonePreview] = useState<FileEntry | null>(null);
  const [moveTargets, setMoveTargets] = useState<string[] | null>(null);
  const [movingFolderPath, setMovingFolderPath] = useState<string | null>(null);
  const [shareTarget, setShareTarget] = useState<{ path: string; isDir: boolean } | null>(null);
  const [bulkRenameOpen, setBulkRenameOpen] = useState(false);
  const [toast, setToast] = useState<{
    msg: string;
    isError: boolean;
    actionLabel?: string;
    onAction?: () => void;
  } | null>(null);

  // Apply client-side sort on loaded items when paged recursive is active and user picked non-name sort
  const displayedFiles = useMemo(() => {
    if (!pagedRecursive || sortBy === 'name') return files;
    const copy = [...files];
    const dir = sortOrder === 'desc' ? -1 : 1;
    if (sortBy === 'size') {
      copy.sort((a, b) => (a.size - b.size) * dir);
    } else if (sortBy === 'date') {
      copy.sort((a, b) => (a.modTime - b.modTime) * dir);
    } else if (sortBy === 'type') {
      copy.sort((a, b) => a.category.localeCompare(b.category) * dir || a.ext.localeCompare(b.ext) * dir);
    }
    return copy;
  }, [files, pagedRecursive, sortBy, sortOrder]);

  // Only non-folder files open in ViewerModal
  const viewableFiles = useMemo(() => displayedFiles.filter((f) => !f.isDir), [displayedFiles]);

  const notify = useCallback(
    (msg: string, isError = false, action?: { label: string; onClick: () => void }) => {
      setToast({
        msg,
        isError,
        actionLabel: action?.label,
        onAction: action?.onClick,
      });
    },
    []
  );

  useEffect(() => {
    if (!toast) return;
    const ms = toast.onAction ? 6500 : 3200;
    const t = setTimeout(() => setToast(null), ms);
    return () => clearTimeout(t);
  }, [toast]);

  // Debounce search input slightly
  useEffect(() => {
    const t = setTimeout(() => setDebouncedSearch(search), 180);
    return () => clearTimeout(t);
  }, [search]);

  // Bootstrap auth check
  const checkAuth = useCallback(async () => {
    try {
      const me = await api.authMe();
      setAuth(me);
      if (me.authenticated) {
        const [cfg, scRes] = await Promise.all([
          api.config(),
          api.shortcuts().catch(() => ({ shortcuts: [] })),
        ]);
        setConfig(cfg);
        setTrashCount(cfg.trashCount ?? 0);
        setShortcuts(scRes.shortcuts ?? []);
      }
    } catch {
      setAuth({ enabled: true, authenticated: false, username: '', role: '', canEdit: false });
    }
  }, []);

  useEffect(() => {
    setUnauthorizedHandler(() => {
      setAuth((prev) => (prev ? { ...prev, authenticated: false } : prev));
    });
    void checkAuth();
  }, [checkAuth]);

  const fetchFiles = useCallback(async () => {
    if (!auth?.authenticated) return;
    loadAllStopRef.current = true;
    setLoadingAll(false);
    const gen = ++fetchGenRef.current;
    setLoadingFiles(true);
    try {
      const res = await api.files({
        path: currentPath,
        recursive,
        types: selectedTypes,
        sort: sortBy,
        order: sortOrder,
        q: debouncedSearch,
        seed: shuffleSeed,
      });
      if (gen !== fetchGenRef.current) return;
      setFiles(res.files);
      setCounts(res.counts);
      setListNotice(res.notice ?? '');
      setHasMore(!!res.hasMore);
      setNextCursor(res.nextCursor ?? '');
      setPagedRecursive(!!res.paged);
      setScannedDirs(res.scannedDirs ?? 0);
      setCurrentDepth(res.currentDepth ?? 0);
    } catch (err) {
      if (gen !== fetchGenRef.current) return;
      if (err instanceof ApiError && err.status === 403 && currentPath !== '') {
        setCurrentPath('');
      }
      notify(err instanceof ApiError ? err.message : 'Failed to list files', true);
    } finally {
      if (gen === fetchGenRef.current) {
        setLoadingFiles(false);
      }
    }
  }, [
    auth?.authenticated,
    currentPath,
    recursive,
    selectedTypes,
    sortBy,
    sortOrder,
    debouncedSearch,
    shuffleSeed,
    notify,
  ]);

  const loadMoreFiles = useCallback(async (): Promise<{ hasMore: boolean; nextCursor: string }> => {
    if (!auth?.authenticated || !hasMore || !nextCursor || loadingMore) {
      return { hasMore: false, nextCursor: '' };
    }
    const gen = fetchGenRef.current;
    setLoadingMore(true);
    try {
      const res = await api.files({
        path: currentPath,
        recursive: true,
        types: selectedTypes,
        sort: sortBy,
        order: sortOrder,
        q: debouncedSearch,
        seed: shuffleSeed,
        cursor: nextCursor,
      });
      if (gen !== fetchGenRef.current) {
        return { hasMore: false, nextCursor: '' };
      }
      setFiles((prev) => {
        const seen = new Set(prev.map((f) => f.path));
        const merged = [...prev];
        for (const f of res.files) {
          if (!seen.has(f.path)) {
            seen.add(f.path);
            merged.push(f);
          }
        }
        return merged;
      });
      setCounts(res.counts);
      const more = !!res.hasMore;
      const cur = res.nextCursor ?? '';
      setHasMore(more);
      setNextCursor(cur);
      setScannedDirs(res.scannedDirs ?? 0);
      setCurrentDepth(res.currentDepth ?? 0);
      return { hasMore: more, nextCursor: cur };
    } catch (err) {
      if (err instanceof ApiError && err.status === 410) {
        notify('Folder session expired — refreshing from layer 0');
        void fetchFiles();
      } else {
        notify(err instanceof ApiError ? err.message : 'Failed to load next page', true);
      }
      return { hasMore: false, nextCursor: '' };
    } finally {
      if (gen === fetchGenRef.current) {
        setLoadingMore(false);
      }
    }
  }, [
    auth?.authenticated,
    hasMore,
    nextCursor,
    loadingMore,
    currentPath,
    selectedTypes,
    sortBy,
    sortOrder,
    debouncedSearch,
    shuffleSeed,
    notify,
    fetchFiles,
  ]);

  const handleLoadAllRemaining = useCallback(async () => {
    if (!hasMore || !nextCursor || loadingAll) return;
    loadAllStopRef.current = false;
    setLoadingAll(true);
    const gen = fetchGenRef.current;
    let cur = nextCursor;
    let more: boolean = hasMore;
    try {
      while (more && cur && !loadAllStopRef.current && gen === fetchGenRef.current) {
        const res = await api.files({
          path: currentPath,
          recursive: true,
          types: selectedTypes,
          sort: sortBy,
          order: sortOrder,
          q: debouncedSearch,
          seed: shuffleSeed,
          cursor: cur,
        });
        if (gen !== fetchGenRef.current) break;
        setFiles((prev) => {
          const seen = new Set(prev.map((f) => f.path));
          const merged = [...prev];
          for (const f of res.files) {
            if (!seen.has(f.path)) {
              seen.add(f.path);
              merged.push(f);
            }
          }
          return merged;
        });
        setCounts(res.counts);
        more = !!res.hasMore;
        cur = res.nextCursor ?? '';
        setHasMore(more);
        setNextCursor(cur);
        setScannedDirs(res.scannedDirs ?? 0);
        setCurrentDepth(res.currentDepth ?? 0);
      }
    } catch (err) {
      notify(err instanceof ApiError ? err.message : 'Load all interrupted', true);
    } finally {
      setLoadingAll(false);
    }
  }, [
    hasMore,
    nextCursor,
    loadingAll,
    currentPath,
    selectedTypes,
    sortBy,
    sortOrder,
    debouncedSearch,
    shuffleSeed,
    notify,
  ]);

  useEffect(() => {
    void fetchFiles();
  }, [fetchFiles]);

  // Clear selection when folder or filters change
  useEffect(() => {
    setSelectedPaths(new Set());
    lastSelectedIdxRef.current = null;
  }, [currentPath, recursive, selectedTypes]);

  // Keep lastViewedPath synced as user steps through items inside ViewerModal
  const activeViewerPath =
    viewerIndex !== null && viewableFiles[viewerIndex] ? viewableFiles[viewerIndex].path : null;

  useEffect(() => {
    if (activeViewerPath) {
      setLastViewedPath(activeViewerPath);
    }
  }, [activeViewerPath]);

  const selectedFiles = useMemo(
    () => viewableFiles.filter((f) => selectedPaths.has(f.path)),
    [viewableFiles, selectedPaths]
  );

  function handleToggleAllTypes() {
    setSelectedTypes((prev) =>
      prev.length === ALL_FILTER_BUCKETS.length ? [] : [...ALL_FILTER_BUCKETS]
    );
  }

  function handleToggleType(t: FilterBucket) {
    setSelectedTypes((prev) =>
      prev.includes(t) ? prev.filter((x) => x !== t) : [...prev, t]
    );
  }

  function handleToggleSelect(path: string, shiftKey: boolean) {
    const idx = viewableFiles.findIndex((f) => f.path === path);
    setSelectedPaths((prev) => {
      const next = new Set(prev);
      if (shiftKey && lastSelectedIdxRef.current !== null && idx >= 0) {
        const start = Math.min(lastSelectedIdxRef.current, idx);
        const end = Math.max(lastSelectedIdxRef.current, idx);
        for (let i = start; i <= end; i++) {
          next.add(viewableFiles[i].path);
        }
      } else {
        if (next.has(path)) {
          next.delete(path);
        } else {
          next.add(path);
        }
      }
      return next;
    });
    if (idx >= 0) lastSelectedIdxRef.current = idx;
  }

  async function handleUploadFiles(fileList: File[]) {
    if (config.readOnly || fileList.length === 0) return;
    const controller = new AbortController();
    uploadAbortRef.current = controller;
    setUploading(true);
    let completed = 0;
    try {
      for (let i = 0; i < fileList.length; i++) {
        const f = fileList[i];
        setUploadState({
          fileIndex: i + 1,
          totalFiles: fileList.length,
          filename: f.name,
          uploadedBytes: 0,
          totalBytes: f.size,
          resumed: false,
        });
        await api.uploadFileResumable(
          currentPath,
          f,
          ({ uploadedBytes, totalBytes, resumed }) => {
            setUploadState({
              fileIndex: i + 1,
              totalFiles: fileList.length,
              filename: f.name,
              uploadedBytes,
              totalBytes,
              resumed,
            });
          },
          controller.signal
        );
        completed++;
      }
      notify(
        `Uploaded ${completed} file${completed === 1 ? '' : 's'} to ${currentPath ? `/${currentPath}` : '/'}`
      );
      await fetchFiles();
    } catch (err) {
      if (err instanceof DOMException && err.name === 'AbortError') {
        notify(
          completed > 0
            ? `Upload cancelled (${completed} completed)`
            : 'Upload cancelled'
        );
        if (completed > 0) await fetchFiles();
      } else {
        notify(err instanceof ApiError ? err.message : 'Upload failed', true);
        if (completed > 0) await fetchFiles();
      }
    } finally {
      uploadAbortRef.current = null;
      setUploading(false);
      setUploadState(null);
    }
  }

  async function deleteFilePaths(paths: string[]) {
    if (config.readOnly || paths.length === 0) return;
    if (config.deleteMode === 'permanent') {
      const ok = window.confirm(
        `Permanently delete ${paths.length === 1 ? 'this file' : `${paths.length} selected file(s)`}? This cannot be undone.`
      );
      if (!ok) return;
    }
    try {
      const res = await api.delete(paths);
      setSelectedPaths(new Set());
      setSelectMode(false);
      if (res.mode === 'trash' && res.deleted.length > 0) {
        setTrashCount((c) => c + res.deleted.length);
        const undoIds = res.trashIds ?? [];
        notify(
          `Moved ${res.deleted.length} file${res.deleted.length === 1 ? '' : 's'} to Trash`,
          false,
          undoIds.length > 0
            ? {
                label: 'Undo',
                onClick: () => {
                  void api.trashRestore(undoIds).then(async () => {
                    setTrashCount((c) => Math.max(0, c - undoIds.length));
                    setTreeRefresh((n) => n + 1);
                    await fetchFiles();
                    notify(`Restored ${undoIds.length} file${undoIds.length === 1 ? '' : 's'}`);
                  });
                },
              }
            : undefined
        );
      } else {
        notify(`Deleted ${res.deleted.length} file${res.deleted.length === 1 ? '' : 's'}`);
      }
      await fetchFiles();
    } catch (err) {
      notify(err instanceof ApiError ? err.message : 'Delete failed', true);
    }
  }

  async function handleBatchDelete() {
    await deleteFilePaths(Array.from(selectedPaths));
  }

  async function handleRenameSingleFile(file: FileEntry) {
    if (config.readOnly) return;
    const nextName = window.prompt(`Rename "${file.name}" to:`, file.name);
    if (!nextName || !nextName.trim() || nextName.trim() === file.name) return;
    try {
      const res = await api.rename(file.path, nextName.trim());
      setFiles((prev) => prev.map((f) => (f.path === file.path ? res.entry : f)));
      if (lastViewedPath === file.path) setLastViewedPath(res.entry.path);
      notify(`Renamed to ${res.entry.name}`);
    } catch (err) {
      notify(err instanceof ApiError ? err.message : 'Rename failed', true);
    }
  }

  async function handleRotateSingleFile(file: FileEntry, dir: 'cw' | 'ccw') {
    if (config.readOnly || !file.rotatable) return;
    try {
      const res = await api.rotate(file.path, dir);
      setFiles((prev) => prev.map((f) => (f.path === file.path ? res.entry : f)));
      notify(`Rotated ${file.name} ${dir === 'cw' ? '90° right' : '90° left'}`);
    } catch (err) {
      notify(err instanceof ApiError ? err.message : 'Rotate failed', true);
    }
  }

  function handleQuickShareFile(file: FileEntry) {
    setShareTarget({ path: file.path, isDir: false });
  }

  async function performMove(paths: string[], targetDir: string) {
    if (config.readOnly || paths.length === 0) return;
    const res = await api.move(paths, targetDir);
    const movedItems = res.moved;
    const movedCount = movedItems.length;
    if (movedCount > 0) {
      const actuallyMoved = movedItems.filter((m) => m.from !== m.entry.path);
      notify(
        `Moved ${movedCount} file${movedCount === 1 ? '' : 's'} to ${targetDir ? `/${targetDir}` : '/'}`,
        false,
        actuallyMoved.length > 0
          ? {
              label: 'Undo',
              onClick: () => {
                void (async () => {
                  // Group moved files by their original parent directory and move them back
                  const byOrigDir = new Map<string, string[]>();
                  for (const m of actuallyMoved) {
                    const origDir = m.from.includes('/')
                      ? m.from.slice(0, m.from.lastIndexOf('/'))
                      : '';
                    const arr = byOrigDir.get(origDir) ?? [];
                    arr.push(m.entry.path);
                    byOrigDir.set(origDir, arr);
                  }
                  for (const [origDir, movedPaths] of byOrigDir.entries()) {
                    await api.move(movedPaths, origDir);
                  }
                  setTreeRefresh((n) => n + 1);
                  await fetchFiles();
                  notify(`Undid move of ${actuallyMoved.length} file(s)`);
                })();
              },
            }
          : undefined
      );
    }
    if (res.errors.length > 0) {
      notify(`${res.errors.length} failed: ${res.errors[0].error}`, true);
    }

    if (viewerIndex !== null && paths.length === 1 && movedCount === 1) {
      const movedEntry = res.moved[0].entry;
      const staysVisible = recursive
        ? currentPath === '' ||
          movedEntry.dir === currentPath ||
          movedEntry.dir.startsWith(currentPath + '/')
        : movedEntry.dir === currentPath;

      if (staysVisible) {
        setFiles((prev) => prev.map((f) => (f.path === paths[0] ? movedEntry : f)));
        setLastViewedPath(movedEntry.path);
      } else {
        setFiles((prev) => {
          const next = prev.filter((f) => f.path !== paths[0]);
          const nextViewableLen = next.filter((f) => !f.isDir).length;
          setViewerIndex(nextViewableLen === 0 ? null : Math.min(viewerIndex, nextViewableLen - 1));
          return next;
        });
      }
    }

    if (standalonePreview && paths.includes(standalonePreview.path) && movedCount === 1) {
      setStandalonePreview(res.moved[0].entry);
    }

    setSelectedPaths(new Set());
    setSelectMode(false);
    setTreeRefresh((n) => n + 1);
    await fetchFiles();
  }

  async function handleConfirmMove(targetDir: string) {
    if (!moveTargets || moveTargets.length === 0) return;
    await performMove(moveTargets, targetDir);
  }

  async function handleCreateFolderIn(parentPath: string) {
    if (config.readOnly) return;
    const name = window.prompt(
      `New folder name inside ${parentPath ? `/${parentPath}` : '/'}:`
    );
    if (!name || !name.trim()) return;
    const clean = name.trim().replace(/^\/+|\/+$/g, '');
    const full = parentPath ? `${parentPath}/${clean}` : clean;
    try {
      await api.createFolder(full);
      setTreeRefresh((n) => n + 1);
      notify(`Created folder ${full}`);
      await fetchFiles();
    } catch (err) {
      notify(err instanceof ApiError ? err.message : 'Could not create folder', true);
    }
  }

  async function handleRenameFolder(dirPath: string) {
    if (config.readOnly || !dirPath) return;
    const oldName = dirPath.split('/').pop() || dirPath;
    const nextName = window.prompt(`Rename folder "${oldName}" to:`, oldName);
    if (!nextName || !nextName.trim() || nextName.trim() === oldName) return;
    try {
      const res = await api.renameFolder(dirPath, nextName.trim());
      if (currentPath === dirPath) {
        setCurrentPath(res.path);
      } else if (currentPath.startsWith(dirPath + '/')) {
        setCurrentPath(res.path + currentPath.slice(dirPath.length));
      }
      setTreeRefresh((n) => n + 1);
      notify(`Renamed folder to ${res.name}`);
      await fetchFiles();
    } catch (err) {
      notify(err instanceof ApiError ? err.message : 'Rename folder failed', true);
    }
  }

  async function handleConfirmMoveFolder(targetDir: string) {
    if (!movingFolderPath || config.readOnly) return;
    const fromPath = movingFolderPath;
    const res = await api.moveFolder(fromPath, targetDir);
    if (currentPath === fromPath) {
      setCurrentPath(res.path);
    } else if (currentPath.startsWith(fromPath + '/')) {
      setCurrentPath(res.path + currentPath.slice(fromPath.length));
    }
    setTreeRefresh((n) => n + 1);
    notify(`Moved folder to /${res.path}`);
    await fetchFiles();
  }

  async function handleDeleteFolder(dirPath: string) {
    if (config.readOnly || !dirPath) return;
    const msg =
      config.deleteMode === 'permanent'
        ? `Permanently delete folder "/${dirPath}" and ALL files inside it? This cannot be undone.`
        : `Move folder "/${dirPath}" and its contents to Trash?`;
    if (!window.confirm(msg)) return;
    try {
      const res = await api.deleteFolder(dirPath);
      if (currentPath === dirPath || currentPath.startsWith(dirPath + '/')) {
        const parent = dirPath.includes('/') ? dirPath.slice(0, dirPath.lastIndexOf('/')) : '';
        setCurrentPath(parent);
      }
      if (res.mode === 'trash') {
        setTrashCount((c) => c + 1);
      }
      setTreeRefresh((n) => n + 1);
      notify(
        res.mode === 'permanent'
          ? `Deleted folder /${dirPath}`
          : `Moved folder /${dirPath} to Trash`,
        false,
        res.mode === 'trash' && res.trashId
          ? {
              label: 'Undo',
              onClick: () => {
                void api.trashRestore([res.trashId!]).then(async () => {
                  setTrashCount((c) => Math.max(0, c - 1));
                  setTreeRefresh((n) => n + 1);
                  await fetchFiles();
                  notify(`Restored folder /${dirPath}`);
                });
              },
            }
          : undefined
      );
      await fetchFiles();
    } catch (err) {
      notify(err instanceof ApiError ? err.message : 'Delete folder failed', true);
    }
  }

  const shortcutPathSet = useMemo(() => new Set(shortcuts.map((s) => s.path)), [shortcuts]);

  async function handleToggleShortcut(dirPath: string, defaultLabel?: string) {
    if (!dirPath) return;
    try {
      if (shortcutPathSet.has(dirPath)) {
        const res = await api.deleteShortcut(dirPath);
        setShortcuts(res.shortcuts);
        notify('Removed shortcut');
      } else {
        const res = await api.upsertShortcut(dirPath, defaultLabel);
        setShortcuts(res.shortcuts);
        notify(`Shortcut "${defaultLabel || dirPath.split('/').pop() || dirPath}" added`);
      }
    } catch (err) {
      notify(err instanceof ApiError ? err.message : 'Shortcut update failed', true);
    }
  }

  async function handleRenameShortcut(dirPath: string, currentLabel: string) {
    const next = window.prompt(`Rename shortcut for "/${dirPath}":`, currentLabel);
    if (!next || !next.trim() || next.trim() === currentLabel) return;
    try {
      const res = await api.upsertShortcut(dirPath, next.trim());
      setShortcuts(res.shortcuts);
      notify(`Shortcut renamed to "${next.trim()}"`);
    } catch (err) {
      notify(err instanceof ApiError ? err.message : 'Rename shortcut failed', true);
    }
  }

  async function handleRemoveShortcut(dirPath: string) {
    try {
      const res = await api.deleteShortcut(dirPath);
      setShortcuts(res.shortcuts);
      notify('Removed shortcut');
    } catch (err) {
      notify(err instanceof ApiError ? err.message : 'Remove shortcut failed', true);
    }
  }

  async function handleRenameMountLabel(mountId: string, currentLabel: string) {
    const next = window.prompt(
      `Rename display label for mount "/${mountId}" (keeps disk path & permissions unchanged):`,
      currentLabel
    );
    if (!next || next.trim() === '' || next.trim() === currentLabel) return;
    try {
      const res = await api.adminRenameMount(mountId, next.trim());
      notify(`Mount "${mountId}" renamed to "${res.label}"`);
      const cfg = await api.config();
      setConfig(cfg);
      setTreeRefresh((n) => n + 1);
      await fetchFiles();
    } catch (err) {
      notify(err instanceof ApiError ? err.message : 'Rename mount label failed', true);
    }
  }

  async function handleLogout() {
    await api.logout();
    setAuth((prev) => (prev ? { ...prev, authenticated: false } : prev));
  }

  if (auth === null) {
    return (
      <div className="flex h-full items-center justify-center bg-zinc-950 text-xs text-zinc-500">
        Loading...
      </div>
    );
  }

  if (auth.enabled && !auth.authenticated) {
    return (
      <LoginView
        onSuccess={(u) => {
          setAuth({
            enabled: true,
            authenticated: true,
            username: u.username,
            role: u.role,
            canEdit: u.canEdit,
          });
          setCurrentPath('');
          setActiveSection('files');
          setTreeRefresh((n) => n + 1);
          void Promise.all([
            api.config(),
            api.shortcuts().catch(() => ({ shortcuts: [] })),
          ]).then(([cfg, scRes]) => {
            setConfig(cfg);
            setTrashCount(cfg.trashCount ?? 0);
            setShortcuts(scRes.shortcuts ?? []);
          });
        }}
      />
    );
  }

  const isAdmin = auth.role === 'admin' || !!config.isAdmin;
  const currentMountId = currentPath ? currentPath.split('/')[0] : '';
  const currentMountReadOnly = !!(
    config.multiMount &&
    currentMountId &&
    config.mounts?.some((m) => m.id === currentMountId && m.readOnly)
  );
  const effectiveReadOnly = config.readOnly || currentMountReadOnly;

  return (
    <div className="flex h-full w-full overflow-hidden bg-zinc-950 text-zinc-100">
      <input
        ref={uploadInputRef}
        type="file"
        multiple
        className="hidden"
        onChange={(e) => {
          const picked = Array.from(e.target.files || []);
          e.target.value = '';
          if (picked.length > 0) void handleUploadFiles(picked);
        }}
      />

      <SidebarTree
        currentPath={currentPath}
        onSelectPath={(p) => {
          setActiveSection('files');
          setCurrentPath(p);
          setViewerIndex(null);
        }}
        refreshToken={treeRefresh}
        mobileOpen={mobileMenuOpen}
        onCloseMobile={() => setMobileMenuOpen(false)}
        showTrash={config.deleteMode === 'trash' && !config.readOnly}
        isAdmin={isAdmin}
        readOnly={config.readOnly}
        multiMount={!!config.multiMount}
        shortcuts={shortcuts}
        deleteMode={config.deleteMode}
        activeSection={activeSection}
        trashCount={trashCount}
        onSelectSection={(sec) => {
          setActiveSection(sec);
          setViewerIndex(null);
        }}
        folderActions={{
          onBrowseRecursive: (dirPath) => {
            setCurrentPath(dirPath);
            setRecursive(true);
            setActiveSection('files');
            setViewerIndex(null);
          },
          onCreateSubfolder: (parentPath) => void handleCreateFolderIn(parentPath),
          onRenameFolder: (dirPath) => void handleRenameFolder(dirPath),
          onMoveFolder: (dirPath) => setMovingFolderPath(dirPath),
          onDeleteFolder: (dirPath) => void handleDeleteFolder(dirPath),
          onDuplicatesHere: (dirPath) => {
            setCurrentPath(dirPath);
            setActiveSection('duplicates');
            setViewerIndex(null);
          },
          onStatsHere: (dirPath) => {
            setCurrentPath(dirPath);
            setActiveSection('stats');
            setViewerIndex(null);
          },
          onShareFolder: (dirPath) => {
            setShareTarget({ path: dirPath, isDir: true });
          },
          onRenameMountLabel: (mountId, currentLabel) =>
            void handleRenameMountLabel(mountId, currentLabel),
          onToggleShortcut: (dirPath, defaultLabel) =>
            void handleToggleShortcut(dirPath, defaultLabel),
          onRenameShortcut: (dirPath, currentLabel) =>
            void handleRenameShortcut(dirPath, currentLabel),
          onRemoveShortcut: (dirPath) => void handleRemoveShortcut(dirPath),
          onDropMoveFiles: (paths, targetDir) => {
            void performMove(paths, targetDir).catch((err) => {
              notify(err instanceof ApiError ? err.message : 'Move failed', true);
            });
          },
        }}
      />

      <main className="flex min-w-0 flex-1 flex-col overflow-hidden">
        {activeSection === 'admin' && isAdmin ? (
          <AdminUsersView
            currentUsername={auth.username}
            multiMount={!!config.multiMount}
            onOpenMobileMenu={() => setMobileMenuOpen(true)}
            onSelfPermissionsChanged={() => {
              setTreeRefresh((n) => n + 1);
              void checkAuth();
              void fetchFiles();
            }}
            onMountLabelRenamed={() => {
              void api.config().then((cfg) => setConfig(cfg));
              setTreeRefresh((n) => n + 1);
              void fetchFiles();
            }}
            onNotify={notify}
          />
        ) : activeSection === 'trash' ? (
          <TrashView
            onOpenMobileMenu={() => setMobileMenuOpen(true)}
            onCountChange={setTrashCount}
            onRestoredAny={() => {
              setTreeRefresh((n) => n + 1);
              void fetchFiles();
            }}
            onNotify={notify}
          />
        ) : activeSection === 'duplicates' ? (
          <DuplicatesView
            scopePath={currentPath}
            multiMount={!!config.multiMount}
            mounts={config.mounts}
            readOnly={effectiveReadOnly}
            deleteMode={config.deleteMode}
            onOpenMobileMenu={() => setMobileMenuOpen(true)}
            onOpenFilePreview={(file) => setStandalonePreview(file)}
            onDeletedAny={(count) => {
              if (config.deleteMode === 'trash') {
                setTrashCount((c) => c + count);
              }
              void fetchFiles();
            }}
            onNotify={notify}
          />
        ) : activeSection === 'stats' ? (
          <StorageStatsView
            scopePath={currentPath}
            multiMount={!!config.multiMount}
            mounts={config.mounts}
            readOnly={effectiveReadOnly}
            deleteMode={config.deleteMode}
            onOpenMobileMenu={() => setMobileMenuOpen(true)}
            onJumpToFolder={(dirPath) => {
              setCurrentPath(dirPath);
              setActiveSection('files');
            }}
            onOpenFilePreview={(file) => setStandalonePreview(file)}
            onDeletedAny={(count) => {
              if (config.deleteMode === 'trash') {
                setTrashCount((c) => c + count);
              }
              void fetchFiles();
            }}
            onNotify={notify}
          />
        ) : (
          <>
            <Toolbar
              currentPath={currentPath}
              onNavigate={(p) => {
                setCurrentPath(p);
                setViewerIndex(null);
              }}
              recursive={recursive}
              onToggleRecursive={() => setRecursive((r) => !r)}
              selectedTypes={selectedTypes}
              onToggleAllTypes={handleToggleAllTypes}
              onToggleType={handleToggleType}
              counts={counts}
              hasMore={hasMore}
              search={search}
              onSearch={setSearch}
              sortBy={sortBy}
              onSortBy={(s) => {
                setSortBy(s);
                if (s === 'random') setShuffleSeed(Date.now());
              }}
              sortOrder={sortOrder}
              onToggleSortOrder={() =>
                setSortOrder((o) => (o === 'asc' ? 'desc' : 'asc'))
              }
              onReshuffle={() => setShuffleSeed(Date.now())}
              viewMode={viewMode}
              onViewMode={setViewMode}
              selectMode={selectMode}
              onToggleSelectMode={() => {
                setSelectMode((v) => {
                  if (v) setSelectedPaths(new Set());
                  return !v;
                });
              }}
              onOpenMobileMenu={() => setMobileMenuOpen(true)}
              onCreateFolder={() => void handleCreateFolderIn(currentPath)}
              onUploadClick={() => uploadInputRef.current?.click()}
              uploading={uploading}
              readOnly={effectiveReadOnly}
              multiMount={!!config.multiMount}
              mountLabels={config.mountLabels}
              authEnabled={auth.enabled}
              username={auth.username}
              onLogout={() => void handleLogout()}
            />

            <FileGrid
              files={displayedFiles}
              currentPath={currentPath}
              recursive={recursive}
              viewMode={viewMode}
              loading={loadingFiles}
              readOnly={effectiveReadOnly}
              isAdmin={isAdmin}
              multiMount={!!config.multiMount}
              shortcutPaths={shortcutPathSet}
              notice={listNotice}
              hasMore={hasMore}
              loadingMore={loadingMore}
              loadingAll={loadingAll}
              scannedDirs={scannedDirs}
              currentDepth={currentDepth}
              onLoadMore={() => void loadMoreFiles()}
              onLoadAll={() => void handleLoadAllRemaining()}
              onCancelLoadAll={() => {
                loadAllStopRef.current = true;
              }}
              selectMode={selectMode}
              selectedPaths={selectedPaths}
              highlightedPath={lastViewedPath}
              followPath={activeViewerPath}
              onToggleSelect={handleToggleSelect}
              onSelectAll={() =>
                setSelectedPaths(new Set(viewableFiles.map((f) => f.path)))
              }
              onClearSelection={() => {
                setSelectedPaths(new Set());
              }}
              onOpenFile={(file) => {
                const vIdx = viewableFiles.findIndex((f) => f.path === file.path);
                if (vIdx >= 0) {
                  setLastViewedPath(file.path);
                  setViewerIndex(vIdx);
                }
              }}
              onOpenFolder={(folderPath) => {
                setCurrentPath(folderPath);
                setViewerIndex(null);
              }}
              onBatchMove={() => setMoveTargets(Array.from(selectedPaths))}
              onBatchRename={() => setBulkRenameOpen(true)}
              onBatchDelete={() => void handleBatchDelete()}
              onDropUpload={(dropped) => void handleUploadFiles(dropped)}
              contextActions={{
                onRenameFile: (file) => void handleRenameSingleFile(file),
                onRotateFile: (file, dir) => void handleRotateSingleFile(file, dir),
                onMoveFiles: (paths) => setMoveTargets(paths),
                onDeleteFiles: (paths) => void deleteFilePaths(paths),
                onShareFile: (file) => handleQuickShareFile(file),
                onShareFolder: (dirPath) => setShareTarget({ path: dirPath, isDir: true }),
                onToggleShortcut: (dirPath, defaultLabel) =>
                  void handleToggleShortcut(dirPath, defaultLabel),
                onCopyPath: (filePath) => {
                  void navigator.clipboard?.writeText(`/${filePath}`).catch(() => {});
                  notify('Path copied');
                },
                onBrowseRecursive: (dirPath) => {
                  setCurrentPath(dirPath);
                  setRecursive(true);
                  setActiveSection('files');
                  setViewerIndex(null);
                },
                onCreateSubfolder: (parentPath) => void handleCreateFolderIn(parentPath),
                onRenameFolder: (dirPath) => void handleRenameFolder(dirPath),
                onRenameMountLabel: (mountId, currentLabel) =>
                  void handleRenameMountLabel(mountId, currentLabel),
                onMoveFolder: (dirPath) => setMovingFolderPath(dirPath),
                onDeleteFolder: (dirPath) => void handleDeleteFolder(dirPath),
                onDuplicatesHere: (dirPath) => {
                  setCurrentPath(dirPath);
                  setActiveSection('duplicates');
                  setViewerIndex(null);
                },
                onStatsHere: (dirPath) => {
                  setCurrentPath(dirPath);
                  setActiveSection('stats');
                  setViewerIndex(null);
                },
              }}
              deleteMode={config.deleteMode}
            />
          </>
        )}
      </main>

      {viewerIndex !== null && viewableFiles[viewerIndex] && (
        <ViewerModal
          files={viewableFiles}
          currentIndex={viewerIndex}
          deleteMode={config.deleteMode}
          readOnly={effectiveReadOnly}
          onChangeIndex={setViewerIndex}
          onClose={() => setViewerIndex(null)}
          onRenamed={(oldPath, updated) => {
            setFiles((prev) => prev.map((f) => (f.path === oldPath ? updated : f)));
            setLastViewedPath(updated.path);
          }}
          onUpdated={(updated) => {
            setFiles((prev) => prev.map((f) => (f.path === updated.path ? updated : f)));
          }}
          onRequestMove={(file) => setMoveTargets([file.path])}
          onQuickMove={(file, targetDir) => performMove([file.path], targetDir)}
          onDeleted={(deletedPath, trashIds) => {
            const name = deletedPath.split('/').pop() || deletedPath;
            if (config.deleteMode === 'trash') {
              setTrashCount((c) => c + 1);
              notify(
                `Moved ${name} to Trash`,
                false,
                trashIds && trashIds.length > 0
                  ? {
                      label: 'Undo',
                      onClick: () => {
                        void api.trashRestore(trashIds).then(async () => {
                          setTrashCount((c) => Math.max(0, c - trashIds.length));
                          setTreeRefresh((n) => n + 1);
                          await fetchFiles();
                          notify(`Restored ${name}`);
                        });
                      },
                    }
                  : undefined
              );
            } else {
              notify(`Permanently deleted ${name}`);
            }
            setFiles((prev) => {
              const next = prev.filter((f) => f.path !== deletedPath);
              const nextViewableLen = next.filter((f) => !f.isDir).length;
              setViewerIndex((curr) => {
                if (curr === null || nextViewableLen === 0) return null;
                return Math.min(curr, nextViewableLen - 1);
              });
              return next;
            });
            void fetchFiles();
          }}
          onNotify={notify}
        />
      )}

      {standalonePreview && (
        <ViewerModal
          files={[standalonePreview]}
          currentIndex={0}
          deleteMode={config.deleteMode}
          readOnly={config.readOnly}
          onChangeIndex={() => {}}
          onClose={() => setStandalonePreview(null)}
          onRenamed={(_oldPath, updated) => {
            setStandalonePreview(updated);
            void fetchFiles();
          }}
          onUpdated={(updated) => {
            setStandalonePreview(updated);
            void fetchFiles();
          }}
          onRequestMove={(file) => setMoveTargets([file.path])}
          onQuickMove={(file, targetDir) => performMove([file.path], targetDir)}
          onDeleted={(deletedPath, trashIds) => {
            const name = deletedPath.split('/').pop() || deletedPath;
            if (config.deleteMode === 'trash') {
              setTrashCount((c) => c + 1);
              notify(
                `Moved ${name} to Trash`,
                false,
                trashIds && trashIds.length > 0
                  ? {
                      label: 'Undo',
                      onClick: () => {
                        void api.trashRestore(trashIds).then(async () => {
                          setTrashCount((c) => Math.max(0, c - trashIds.length));
                          await fetchFiles();
                          notify(`Restored ${name}`);
                        });
                      },
                    }
                  : undefined
              );
            } else {
              notify(`Permanently deleted ${name}`);
            }
            setStandalonePreview(null);
            void fetchFiles();
          }}
          onNotify={notify}
        />
      )}

      {moveTargets && (
        <MoveModal
          itemCount={moveTargets.length}
          initialDir={currentPath}
          multiMount={!!config.multiMount}
          onConfirm={handleConfirmMove}
          onClose={() => setMoveTargets(null)}
          onFolderCreated={() => setTreeRefresh((n) => n + 1)}
        />
      )}

      {movingFolderPath && (
        <MoveModal
          itemCount={1}
          title={`Move folder "/${movingFolderPath}" into...`}
          initialDir={
            movingFolderPath.includes('/')
              ? movingFolderPath.slice(0, movingFolderPath.lastIndexOf('/'))
              : ''
          }
          excludePrefix={movingFolderPath}
          multiMount={!!config.multiMount}
          onConfirm={handleConfirmMoveFolder}
          onClose={() => setMovingFolderPath(null)}
          onFolderCreated={() => setTreeRefresh((n) => n + 1)}
        />
      )}

      {bulkRenameOpen && selectedFiles.length > 0 && (
        <BulkRenameModal
          files={selectedFiles}
          onDone={(count) => {
            notify(`Renamed ${count} file${count === 1 ? '' : 's'}`);
            setSelectedPaths(new Set());
            setSelectMode(false);
            void fetchFiles();
          }}
          onClose={() => setBulkRenameOpen(false)}
        />
      )}

      {shareTarget && (
        <ShareModal
          targetPath={shareTarget.path}
          isDir={shareTarget.isDir}
          onClose={() => setShareTarget(null)}
          onNotify={notify}
        />
      )}

      {/* Resumable Chunked Upload Progress Card */}
      {uploadState && (
        <div className="fixed bottom-5 left-5 z-50 w-76 rounded-2xl border border-zinc-700/90 bg-zinc-900/95 p-3.5 shadow-2xl backdrop-blur-md text-xs">
          <div className="flex items-center justify-between gap-2">
            <div className="min-w-0 flex items-center gap-1.5">
              <span className="font-semibold text-zinc-100">
                Uploading {uploadState.fileIndex}/{uploadState.totalFiles}
              </span>
              {uploadState.resumed && (
                <span className="rounded bg-emerald-500/20 px-1.5 py-0.5 text-[10px] font-medium text-emerald-300">
                  Resumed
                </span>
              )}
            </div>
            <button
              type="button"
              onClick={() => uploadAbortRef.current?.abort()}
              className="rounded px-1.5 py-0.5 text-[11px] text-zinc-400 hover:bg-zinc-800 hover:text-red-300"
            >
              Cancel
            </button>
          </div>
          <p title={uploadState.filename} className="mt-1 truncate font-mono text-[11px] text-zinc-300">
            {uploadState.filename}
          </p>
          <div className="mt-2 h-1.5 w-full overflow-hidden rounded-full bg-zinc-800">
            <div
              style={{
                width: `${
                  uploadState.totalBytes > 0
                    ? Math.min(100, Math.round((uploadState.uploadedBytes / uploadState.totalBytes) * 100))
                    : 100
                }%`,
              }}
              className="h-full rounded-full bg-indigo-500 transition-all duration-150"
            />
          </div>
          <div className="mt-1 flex items-center justify-between font-mono text-[10px] text-zinc-400">
            <span>
              {formatBytes(uploadState.uploadedBytes)} / {formatBytes(uploadState.totalBytes)}
            </span>
            <span>
              {uploadState.totalBytes > 0
                ? `${Math.min(100, Math.round((uploadState.uploadedBytes / uploadState.totalBytes) * 100))}%`
                : '100%'}
            </span>
          </div>
        </div>
      )}

      {/* Toast notification with optional Undo action */}
      {toast && (
        <div
          className={`fixed bottom-5 right-5 z-50 flex items-center gap-3 rounded-xl border px-4 py-2.5 text-xs font-medium shadow-2xl backdrop-blur-md ${
            toast.isError
              ? 'border-red-500/40 bg-red-950/90 text-red-200'
              : 'border-zinc-700 bg-zinc-900/95 text-zinc-100'
          }`}
        >
          <span>{toast.msg}</span>
          {toast.actionLabel && toast.onAction && (
            <button
              type="button"
              onClick={() => {
                const fn = toast.onAction;
                setToast(null);
                fn?.();
              }}
              className="rounded-md bg-indigo-600 px-2.5 py-1 text-[11px] font-semibold text-white hover:bg-indigo-500"
            >
              {toast.actionLabel}
            </button>
          )}
        </div>
      )}
    </div>
  );
}
