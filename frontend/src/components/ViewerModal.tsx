import { useEffect, useMemo, useRef, useState } from 'react';
import DOMPurify from 'dompurify';
import { marked } from 'marked';
import {
  Archive,
  Check,
  ChevronLeft,
  ChevronRight,
  Copy,
  Download,
  ExternalLink,
  File,
  FileEdit,
  Folder,
  FolderInput,
  Hash,
  Info,
  Link2,
  Music,
  Pause,
  Pencil,
  Pin,
  Play,
  RotateCcw,
  RotateCw,
  Save,
  Search,
  Share2,
  SlidersHorizontal,
  Trash2,
  WrapText,
  X,
  ZoomIn,
  ZoomOut,
} from 'lucide-react';
import { api, ApiError, archiveEntryUrl, previewUrl, rawUrl } from '../api/client';
import type { ArchiveEntry, FileEntry, FileMetadata, ShareRecord, TextPreview } from '../types';
import { formatBytes, formatDateTime } from '../utils/format';

const QUICK_MOVE_STORAGE_KEY = 'clutter.quickMoveSlots.v1';
const VIDEO_AUTOPLAY_STORAGE_KEY = 'clutter.videoAutoplay.v1';

interface ViewerModalProps {
  files: FileEntry[];
  currentIndex: number;
  deleteMode: 'trash' | 'permanent';
  readOnly: boolean;
  onChangeIndex: (idx: number) => void;
  onClose: () => void;
  onRenamed: (oldPath: string, updated: FileEntry) => void;
  onUpdated: (updated: FileEntry) => void;
  onRequestMove: (file: FileEntry) => void;
  onQuickMove: (file: FileEntry, targetDir: string) => Promise<void>;
  onDeleted: (deletedPath: string, trashIds?: string[]) => void;
  onNotify: (msg: string, isError?: boolean) => void;
}

function loadQuickSlots(): string[] {
  try {
    const raw = localStorage.getItem(QUICK_MOVE_STORAGE_KEY);
    if (!raw) return ['', '', '', '', ''];
    const parsed = JSON.parse(raw);
    if (Array.isArray(parsed)) {
      return [0, 1, 2, 3, 4].map((i) => (typeof parsed[i] === 'string' ? parsed[i] : ''));
    }
  } catch {
    // ignore
  }
  return ['', '', '', '', ''];
}

export function ViewerModal({
  files,
  currentIndex,
  deleteMode,
  readOnly,
  onChangeIndex,
  onClose,
  onRenamed,
  onUpdated,
  onRequestMove,
  onQuickMove,
  onDeleted,
  onNotify,
}: ViewerModalProps) {
  const file = files[currentIndex];
  const [editMode, setEditMode] = useState(false);
  const [renaming, setRenaming] = useState(false);
  const [renameValue, setRenameValue] = useState('');
  const [busyAction, setBusyAction] = useState<string | null>(null);
  const [confirmPermDelete, setConfirmPermDelete] = useState(false);

  // Quick-move pinned slots (1-5)
  const [quickSlots, setQuickSlots] = useState<string[]>(() => loadQuickSlots());
  const [editingSlots, setEditingSlots] = useState(false);
  const [allDirs, setAllDirs] = useState<string[]>([]);

  // Image zoom & pan state: 'fit' or explicit numeric scale (e.g. 1 = 100%, 2 = 200%)
  const [zoomScale, setZoomScale] = useState<'fit' | number>('fit');
  const [imgNatural, setImgNatural] = useState<{ w: number; h: number } | null>(null);
  const imgStageRef = useRef<HTMLDivElement>(null);
  const panStateRef = useRef<{
    active: boolean;
    moved: boolean;
    startX: number;
    startY: number;
    scrollLeft: number;
    scrollTop: number;
  }>({ active: false, moved: false, startX: 0, startY: 0, scrollLeft: 0, scrollTop: 0 });
  const [isPanning, setIsPanning] = useState(false);

  const isZoomed = zoomScale !== 'fit';

  // Slideshow state
  const [slideshowOn, setSlideshowOn] = useState(false);
  const [slideshowSec, setSlideshowSec] = useState(4);

  // Text / Markdown preview & inline edit state
  const [textData, setTextData] = useState<TextPreview | null>(null);
  const [textLoading, setTextLoading] = useState(false);
  const [textError, setTextError] = useState('');
  const [showRawMd, setShowRawMd] = useState(false);
  const [wrapLines, setWrapLines] = useState(true);
  const [copied, setCopied] = useState(false);
  const [editingText, setEditingText] = useState(false);
  const [draftText, setDraftText] = useState('');

  // Archive inspector state
  const [archiveEntries, setArchiveEntries] = useState<ArchiveEntry[]>([]);
  const [archiveTruncated, setArchiveTruncated] = useState(false);
  const [archiveLoading, setArchiveLoading] = useState(false);
  const [archiveError, setArchiveError] = useState('');
  const [archiveSearch, setArchiveSearch] = useState('');
  const [previewArchiveEntry, setPreviewArchiveEntry] = useState<ArchiveEntry | null>(null);
  const [previewArchiveText, setPreviewArchiveText] = useState<string | null>(null);

  // Audio & Video playback toggles
  const [autoAdvanceAudio, setAutoAdvanceAudio] = useState(true);
  const [videoAutoplay, setVideoAutoplay] = useState<boolean>(() => {
    try {
      return localStorage.getItem(VIDEO_AUTOPLAY_STORAGE_KEY) === 'true';
    } catch {
      return false;
    }
  });

  // Info / Metadata drawer (I key)
  const [infoOpen, setInfoOpen] = useState(false);
  const [metaData, setMetaData] = useState<FileMetadata | null>(null);
  const [metaLoading, setMetaLoading] = useState(false);
  const [hashing, setHashing] = useState(false);

  // Share Link popover
  const [shareOpen, setShareOpen] = useState(false);
  const [shareExpiryHours, setShareExpiryHours] = useState(24);
  const [sharePassword, setSharePassword] = useState('');
  const [fileShares, setFileShares] = useState<ShareRecord[]>([]);
  const [shareLoading, setShareLoading] = useState(false);

  function toggleVideoAutoplay() {
    setVideoAutoplay((prev) => {
      const next = !prev;
      try {
        localStorage.setItem(VIDEO_AUTOPLAY_STORAGE_KEY, String(next));
      } catch {
        // ignore
      }
      return next;
    });
  }

  const renameInputRef = useRef<HTMLInputElement>(null);
  const touchStartRef = useRef<{ x: number; y: number } | null>(null);

  const hasPrev = currentIndex > 0;
  const hasNext = currentIndex < files.length - 1;

  // Reset per-file transient states when active file changes
  useEffect(() => {
    setRenaming(false);
    setEditingText(false);
    setConfirmPermDelete(false);
    setZoomScale('fit');
    setImgNatural(null);
    setCopied(false);
    setArchiveSearch('');
    setPreviewArchiveEntry(null);
    setPreviewArchiveText(null);
    setMetaData(null);
    setShareOpen(false);
  }, [file?.path]);

  // Fetch file metadata when Info drawer is open
  useEffect(() => {
    if (!infoOpen || !file) return;
    let cancelled = false;
    setMetaLoading(true);
    api
      .fileInfo(file.path, false)
      .then((res) => {
        if (!cancelled) setMetaData(res.meta);
      })
      .catch(() => {})
      .finally(() => {
        if (!cancelled) setMetaLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [infoOpen, file?.path, file?.modTime]);

  // Fetch existing share links for this file when Share popover opens
  useEffect(() => {
    if (!shareOpen || !file) return;
    let cancelled = false;
    setShareLoading(true);
    api
      .listShares(file.path)
      .then((res) => {
        if (!cancelled) setFileShares(res.shares);
      })
      .catch(() => {})
      .finally(() => {
        if (!cancelled) setShareLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [shareOpen, file?.path]);

  async function handleComputeHash() {
    if (!file) return;
    setHashing(true);
    try {
      const res = await api.fileInfo(file.path, true);
      setMetaData(res.meta);
    } catch (err) {
      onNotify(err instanceof ApiError ? err.message : 'Failed to compute hash', true);
    } finally {
      setHashing(false);
    }
  }

  async function handleCreateShare() {
    if (!file) return;
    setShareLoading(true);
    try {
      const res = await api.createShare(file.path, shareExpiryHours, sharePassword.trim());
      const fullUrl = `${window.location.origin}${res.url}`;
      setFileShares((prev) => [res.share, ...prev]);
      setSharePassword('');
      void navigator.clipboard?.writeText(fullUrl).catch(() => {});
      onNotify('Share link created & copied to clipboard');
    } catch (err) {
      onNotify(err instanceof ApiError ? err.message : 'Failed to create share link', true);
    } finally {
      setShareLoading(false);
    }
  }

  async function handleRevokeShare(token: string) {
    try {
      await api.revokeShare(token);
      setFileShares((prev) => prev.filter((s) => s.token !== token));
      onNotify('Share link revoked');
    } catch (err) {
      onNotify(err instanceof ApiError ? err.message : 'Failed to revoke link', true);
    }
  }

  const ZOOM_STEPS = [0.25, 0.5, 0.75, 1, 1.5, 2, 3, 4];

  function currentNumericZoom(): number {
    if (zoomScale !== 'fit') return zoomScale;
    const stage = imgStageRef.current;
    if (stage && imgNatural && imgNatural.w > 0 && imgNatural.h > 0) {
      const availW = Math.max(100, stage.clientWidth - 32);
      const availH = Math.max(100, stage.clientHeight - 32);
      return Math.min(1, availW / imgNatural.w, availH / imgNatural.h);
    }
    return 1;
  }

  function stepZoom(dir: 1 | -1) {
    const cur = currentNumericZoom();
    if (dir > 0) {
      const next = ZOOM_STEPS.find((z) => z > cur + 0.05) ?? ZOOM_STEPS[ZOOM_STEPS.length - 1];
      setZoomScale(next);
    } else {
      const rev = [...ZOOM_STEPS].reverse();
      const next = rev.find((z) => z < cur - 0.05);
      setZoomScale(next ?? 'fit');
    }
  }

  function toggleFitOr100() {
    if (zoomScale === 'fit') {
      const fitRatio = currentNumericZoom();
      // If natural 100% is practically the same as Fit (small image), zoom to 200% so the button always visibly zooms!
      setZoomScale(fitRatio >= 0.92 ? 2 : 1);
    } else {
      setZoomScale('fit');
    }
  }

  // Load directories when configuring quick-move slots
  useEffect(() => {
    if (!editingSlots) return;
    api
      .dirs()
      .then((res) => setAllDirs(res.dirs))
      .catch(() => {});
  }, [editingSlots]);

  // Persist quick-move slots
  function updateQuickSlot(slotIdx: number, dirPath: string) {
    setQuickSlots((prev) => {
      const next = [...prev];
      next[slotIdx] = dirPath;
      try {
        localStorage.setItem(QUICK_MOVE_STORAGE_KEY, JSON.stringify(next));
      } catch {
        // ignore
      }
      return next;
    });
  }

  // Slideshow timer (pauses in Edit Mode, text editing, or video/audio)
  useEffect(() => {
    if (!slideshowOn || editMode || editingText || renaming) return;
    if (!file || file.category === 'video' || file.category === 'audio') return;
    const t = setInterval(() => {
      if (currentIndex < files.length - 1) {
        onChangeIndex(currentIndex + 1);
      } else {
        onChangeIndex(0);
      }
    }, slideshowSec * 1000);
    return () => clearInterval(t);
  }, [slideshowOn, slideshowSec, editMode, editingText, renaming, file, currentIndex, files.length, onChangeIndex]);

  // Load text / markdown preview
  useEffect(() => {
    if (!file || (file.category !== 'text' && file.category !== 'markdown')) {
      setTextData(null);
      setTextError('');
      return;
    }
    let cancelled = false;
    setTextLoading(true);
    setTextError('');
    api
      .textPreview(file.path, file.modTime)
      .then((res) => {
        if (!cancelled) setTextData(res);
      })
      .catch((err) => {
        if (!cancelled) {
          setTextError(err instanceof ApiError ? err.message : 'Failed to load text preview');
        }
      })
      .finally(() => {
        if (!cancelled) setTextLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [file?.path, file?.modTime, file?.category]);

  // Load archive entries
  useEffect(() => {
    if (!file || file.category !== 'archive') {
      setArchiveEntries([]);
      setArchiveError('');
      return;
    }
    let cancelled = false;
    setArchiveLoading(true);
    setArchiveError('');
    api
      .archiveList(file.path)
      .then((res) => {
        if (!cancelled) {
          setArchiveEntries(res.entries);
          setArchiveTruncated(res.truncated);
        }
      })
      .catch((err) => {
        if (!cancelled) {
          setArchiveError(err instanceof ApiError ? err.message : 'Failed to inspect archive');
        }
      })
      .finally(() => {
        if (!cancelled) setArchiveLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [file?.path, file?.category]);

  // Load archive text entry preview when clicked
  useEffect(() => {
    if (!file || !previewArchiveEntry) {
      setPreviewArchiveText(null);
      return;
    }
    if (previewArchiveEntry.category !== 'text' && previewArchiveEntry.category !== 'markdown') {
      setPreviewArchiveText(null);
      return;
    }
    let cancelled = false;
    fetch(archiveEntryUrl(file.path, previewArchiveEntry.name, false), {
      credentials: 'same-origin',
    })
      .then((r) => r.text())
      .then((txt) => {
        if (!cancelled) setPreviewArchiveText(txt.slice(0, 200_000));
      })
      .catch(() => {
        if (!cancelled) setPreviewArchiveText('Could not load text entry.');
      });
    return () => {
      cancelled = true;
    };
  }, [file, previewArchiveEntry]);

  // Focus & select stem (before extension) when opening inline rename
  useEffect(() => {
    if (renaming && renameInputRef.current) {
      const el = renameInputRef.current;
      el.focus();
      const dotIdx = el.value.lastIndexOf('.');
      if (dotIdx > 0) {
        el.setSelectionRange(0, dotIdx);
      } else {
        el.select();
      }
    }
  }, [renaming]);

  const renderedMarkdown = useMemo(() => {
    if (!file || file.category !== 'markdown' || !textData) return '';
    const html = marked.parse(textData.content, { async: false }) as string;
    return DOMPurify.sanitize(html);
  }, [file, textData]);

  const filteredArchiveEntries = useMemo(() => {
    const q = archiveSearch.trim().toLowerCase();
    if (!q) return archiveEntries;
    return archiveEntries.filter((e) => e.name.toLowerCase().includes(q));
  }, [archiveEntries, archiveSearch]);

  function startRename() {
    if (!file || readOnly) return;
    setRenameValue(file.name);
    setRenaming(true);
  }

  async function submitRename() {
    if (!file) return;
    const trimmed = renameValue.trim();
    if (!trimmed || trimmed === file.name) {
      setRenaming(false);
      return;
    }
    setBusyAction('rename');
    try {
      const res = await api.rename(file.path, trimmed);
      onRenamed(file.path, res.entry);
      setRenaming(false);
      onNotify(`Renamed to ${res.entry.name}`);
    } catch (err) {
      onNotify(err instanceof ApiError ? err.message : 'Rename failed', true);
    } finally {
      setBusyAction(null);
    }
  }

  async function handleRotate(direction: 'cw' | 'ccw') {
    if (!file || readOnly || !file.rotatable) return;
    setBusyAction(direction);
    try {
      const res = await api.rotate(file.path, direction);
      onUpdated(res.entry);
      onNotify(`Rotated ${direction === 'cw' ? '90° right' : '90° left'}`);
    } catch (err) {
      onNotify(err instanceof ApiError ? err.message : 'Rotate failed', true);
    } finally {
      setBusyAction(null);
    }
  }

  async function handleSaveText() {
    if (!file || readOnly) return;
    setBusyAction('saveText');
    try {
      const res = await api.saveText(file.path, draftText);
      onUpdated(res.entry);
      setTextData({
        path: file.path,
        content: draftText,
        truncated: false,
        size: res.entry.size,
      });
      setEditingText(false);
      onNotify(`Saved ${file.name}`);
    } catch (err) {
      onNotify(err instanceof ApiError ? err.message : 'Save failed', true);
    } finally {
      setBusyAction(null);
    }
  }

  async function handleDelete() {
    if (!file || readOnly) return;
    if (deleteMode === 'permanent' && !confirmPermDelete) {
      setConfirmPermDelete(true);
      return;
    }
    setBusyAction('delete');
    try {
      const res = await api.delete([file.path]);
      onDeleted(file.path, res.trashIds);
    } catch (err) {
      onNotify(err instanceof ApiError ? err.message : 'Delete failed', true);
    } finally {
      setBusyAction(null);
      setConfirmPermDelete(false);
    }
  }

  async function triggerQuickMove(slotIdx: number) {
    if (!file || readOnly) return;
    const targetDir = quickSlots[slotIdx];
    if (targetDir === '') {
      setEditingSlots(true);
      onNotify(`Pin a folder to slot ${slotIdx + 1} first`);
      return;
    }
    setBusyAction(`slot-${slotIdx}`);
    try {
      await onQuickMove(file, targetDir === '/' ? '' : targetDir);
    } catch (err) {
      onNotify(err instanceof ApiError ? err.message : 'Quick move failed', true);
    } finally {
      setBusyAction(null);
    }
  }

  // Keyboard shortcuts (including Edit Mode triage shortcuts & Ctrl+S text save)
  useEffect(() => {
    function onKeyDown(e: KeyboardEvent) {
      if (editingText) {
        if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 's') {
          e.preventDefault();
          void handleSaveText();
        } else if (e.key === 'Escape') {
          e.preventDefault();
          setEditingText(false);
        }
        return;
      }

      if (renaming) {
        if (e.key === 'Escape') {
          e.preventDefault();
          setRenaming(false);
        }
        return;
      }

      const inInput =
        e.target instanceof HTMLInputElement ||
        e.target instanceof HTMLTextAreaElement ||
        e.target instanceof HTMLSelectElement;

      if (e.key === 'Escape') {
        e.preventDefault();
        if (shareOpen) {
          setShareOpen(false);
        } else if (previewArchiveEntry) {
          setPreviewArchiveEntry(null);
        } else if (editingSlots) {
          setEditingSlots(false);
        } else {
          onClose();
        }
        return;
      }

      if (inInput) return;

      if (e.key === 'ArrowLeft' && hasPrev) {
        e.preventDefault();
        onChangeIndex(currentIndex - 1);
      } else if (e.key === 'ArrowRight' && hasNext) {
        e.preventDefault();
        onChangeIndex(currentIndex + 1);
      } else if (e.key === 'i' || e.key === 'I') {
        e.preventDefault();
        setInfoOpen((v) => !v);
      } else if (file?.category === 'image' && (e.key === '+' || e.key === '=')) {
        e.preventDefault();
        stepZoom(1);
      } else if (file?.category === 'image' && e.key === '-') {
        e.preventDefault();
        stepZoom(-1);
      } else if (file?.category === 'image' && e.key === '0') {
        e.preventDefault();
        setZoomScale('fit');
      } else if ((e.key === 'e' || e.key === 'E') && !readOnly) {
        e.preventDefault();
        setEditMode((v) => !v);
      } else if (editMode && !readOnly && !busyAction) {
        if (e.key === '[' && file?.rotatable) {
          e.preventDefault();
          void handleRotate('ccw');
        } else if (e.key === ']' && file?.rotatable) {
          e.preventDefault();
          void handleRotate('cw');
        } else if (e.key === 'r' || e.key === 'R') {
          e.preventDefault();
          startRename();
        } else if (e.key === 'm' || e.key === 'M') {
          e.preventDefault();
          if (file) onRequestMove(file);
        } else if (e.key === 'Delete' || e.key === 'Backspace') {
          e.preventDefault();
          void handleDelete();
        } else if (e.key >= '1' && e.key <= '5') {
          const slotIdx = Number(e.key) - 1;
          if (quickSlots[slotIdx]) {
            e.preventDefault();
            void triggerQuickMove(slotIdx);
          }
        }
      }
    }
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [
    editingText,
    draftText,
    renaming,
    editingSlots,
    previewArchiveEntry,
    hasPrev,
    hasNext,
    currentIndex,
    readOnly,
    editMode,
    busyAction,
    file,
    quickSlots,
    confirmPermDelete,
  ]);

  if (!file) return null;

  function renderStage() {
    const src =
      file.needsPreview || file.needsTranscode
        ? previewUrl(file.path, file.modTime)
        : rawUrl(file.path, file.modTime);

    switch (file.category) {
      case 'image': {
        const displayW =
          zoomScale !== 'fit' && imgNatural ? Math.round(imgNatural.w * zoomScale) : undefined;
        const displayH =
          zoomScale !== 'fit' && imgNatural ? Math.round(imgNatural.h * zoomScale) : undefined;

        return (
          <div
            ref={imgStageRef}
            onWheel={(e) => {
              if (e.ctrlKey || e.metaKey) {
                e.preventDefault();
                stepZoom(e.deltaY < 0 ? 1 : -1);
              }
            }}
            onMouseDown={(e) => {
              if (!isZoomed || e.button !== 0 || !imgStageRef.current) return;
              panStateRef.current = {
                active: true,
                moved: false,
                startX: e.clientX,
                startY: e.clientY,
                scrollLeft: imgStageRef.current.scrollLeft,
                scrollTop: imgStageRef.current.scrollTop,
              };
              setIsPanning(true);
            }}
            onMouseMove={(e) => {
              const p = panStateRef.current;
              if (!p.active || !imgStageRef.current) return;
              const dx = e.clientX - p.startX;
              const dy = e.clientY - p.startY;
              if (Math.abs(dx) > 4 || Math.abs(dy) > 4) p.moved = true;
              imgStageRef.current.scrollLeft = p.scrollLeft - dx;
              imgStageRef.current.scrollTop = p.scrollTop - dy;
            }}
            onMouseUp={() => {
              panStateRef.current.active = false;
              setIsPanning(false);
            }}
            onMouseLeave={() => {
              panStateRef.current.active = false;
              setIsPanning(false);
            }}
            onClick={() => {
              if (panStateRef.current.moved) {
                panStateRef.current.moved = false;
                return;
              }
              toggleFitOr100();
            }}
            className={`flex h-full w-full overflow-auto p-4 select-none ${
              isZoomed
                ? isPanning
                  ? 'cursor-grabbing'
                  : 'cursor-grab'
                : 'cursor-zoom-in'
            }`}
          >
            <img
              key={`${file.path}-${file.modTime}`}
              src={src}
              alt={file.name}
              draggable={false}
              onLoad={(e) => {
                const el = e.currentTarget;
                if (el.naturalWidth > 0 && el.naturalHeight > 0) {
                  setImgNatural({ w: el.naturalWidth, h: el.naturalHeight });
                }
              }}
              style={
                isZoomed && displayW && displayH
                  ? { width: `${displayW}px`, height: `${displayH}px`, maxWidth: 'none', maxHeight: 'none' }
                  : undefined
              }
              className={
                isZoomed
                  ? 'm-auto shrink-0 rounded shadow-2xl'
                  : 'm-auto max-h-full max-w-full rounded object-contain shadow-2xl'
              }
            />
          </div>
        );
      }

      case 'video':
        return (
          <div className="flex h-full w-full flex-col items-center justify-center gap-2 p-4">
            <video
              key={file.path}
              src={src}
              controls
              autoPlay={videoAutoplay}
              playsInline
              className="max-h-full max-w-full rounded-lg bg-black shadow-2xl"
            />
            {file.needsTranscode && (
              <span className="rounded-full border border-zinc-800 bg-zinc-900/90 px-2.5 py-0.5 text-[11px] text-zinc-400">
                Live transcoded via ffmpeg for browser playback
              </span>
            )}
          </div>
        );

      case 'audio':
        return (
          <div className="flex h-full w-full items-center justify-center p-6">
            <div className="w-full max-w-lg rounded-2xl border border-zinc-800 bg-zinc-900/90 p-8 shadow-2xl text-center">
              <div className="mx-auto mb-4 flex h-20 w-20 items-center justify-center rounded-2xl bg-emerald-500/15 text-emerald-400 ring-1 ring-emerald-500/30">
                <Music className="h-10 w-10" />
              </div>
              <p className="truncate text-base font-semibold text-zinc-100">{file.name}</p>
              <p className="mt-1 text-xs text-zinc-400 font-mono">
                {file.dir || '/'} · {formatBytes(file.size)}
              </p>
              <audio
                key={file.path}
                src={rawUrl(file.path, file.modTime)}
                controls
                className="mt-6 w-full"
                onEnded={() => {
                  if (autoAdvanceAudio && hasNext) {
                    onChangeIndex(currentIndex + 1);
                  }
                }}
              />
              <label className="mt-4 inline-flex items-center gap-2 text-xs text-zinc-400 cursor-pointer select-none">
                <input
                  type="checkbox"
                  checked={autoAdvanceAudio}
                  onChange={(e) => setAutoAdvanceAudio(e.target.checked)}
                  className="rounded border-zinc-700 bg-zinc-950 text-indigo-500"
                />
                Auto-advance to next file when finished
              </label>
            </div>
          </div>
        );

      case 'pdf':
        return (
          <div className="h-full w-full p-2 sm:p-4">
            <iframe
              key={file.path}
              src={rawUrl(file.path, file.modTime)}
              title={file.name}
              className="h-full w-full rounded-xl border border-zinc-800 bg-white"
            />
          </div>
        );

      case 'archive':
        return (
          <div className="flex h-full w-full justify-center overflow-hidden p-3 sm:p-6">
            <div className="flex h-full w-full max-w-4xl flex-col overflow-hidden rounded-2xl border border-zinc-800 bg-zinc-900/95 shadow-2xl">
              <div className="flex flex-wrap items-center justify-between gap-2 border-b border-zinc-800 px-4 py-2.5">
                <div className="flex items-center gap-2 text-xs text-zinc-300">
                  <Archive className="h-4 w-4 text-amber-400" />
                  <span className="font-medium">
                    {archiveEntries.length} item{archiveEntries.length === 1 ? '' : 's'} inside archive
                  </span>
                  {archiveTruncated && (
                    <span className="rounded bg-amber-500/15 px-1.5 py-0.5 text-[10px] text-amber-300">
                      Showing first 5,000
                    </span>
                  )}
                </div>
                <div className="relative">
                  <Search className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-zinc-500" />
                  <input
                    type="text"
                    value={archiveSearch}
                    onChange={(e) => setArchiveSearch(e.target.value)}
                    placeholder="Filter archive entries..."
                    className="w-48 rounded-lg border border-zinc-800 bg-zinc-950 pl-8 pr-3 py-1 text-xs text-zinc-100 placeholder-zinc-500 focus:border-indigo-500 focus:outline-none"
                  />
                </div>
              </div>

              {previewArchiveEntry ? (
                <div className="flex flex-1 flex-col overflow-hidden">
                  <div className="flex items-center justify-between border-b border-zinc-800 bg-zinc-950/60 px-4 py-2 text-xs">
                    <button
                      type="button"
                      onClick={() => setPreviewArchiveEntry(null)}
                      className="flex items-center gap-1 text-indigo-300 hover:text-indigo-200"
                    >
                      <ChevronLeft className="h-3.5 w-3.5" />
                      Back to archive list
                    </button>
                    <span className="truncate font-mono text-zinc-300 max-w-[50%]">
                      {previewArchiveEntry.name}
                    </span>
                    <a
                      href={archiveEntryUrl(file.path, previewArchiveEntry.name, true)}
                      className="flex items-center gap-1 rounded-md bg-zinc-800 px-2 py-1 text-zinc-200 hover:bg-zinc-700"
                    >
                      <Download className="h-3 w-3" />
                      Download
                    </a>
                  </div>
                  <div className="flex-1 overflow-auto p-4 flex items-center justify-center">
                    {previewArchiveEntry.category === 'image' ? (
                      <img
                        src={archiveEntryUrl(file.path, previewArchiveEntry.name, false)}
                        alt={previewArchiveEntry.name}
                        className="max-h-full max-w-full rounded object-contain"
                      />
                    ) : (
                      <pre className="h-full w-full overflow-auto font-mono text-xs text-zinc-200 whitespace-pre-wrap break-words">
                        {previewArchiveText ?? 'Loading entry...'}
                      </pre>
                    )}
                  </div>
                </div>
              ) : (
                <div className="flex-1 overflow-y-auto divide-y divide-zinc-800/60">
                  {archiveLoading ? (
                    <p className="p-6 text-center text-xs text-zinc-500">Reading archive...</p>
                  ) : archiveError ? (
                    <p className="p-6 text-center text-xs text-red-400">{archiveError}</p>
                  ) : filteredArchiveEntries.length === 0 ? (
                    <p className="p-6 text-center text-xs text-zinc-500">No matching entries.</p>
                  ) : (
                    filteredArchiveEntries.map((entry) => {
                      const canInlinePreview =
                        !entry.isDir &&
                        (entry.category === 'image' ||
                          entry.category === 'text' ||
                          entry.category === 'markdown');
                      return (
                        <div
                          key={entry.name}
                          className="flex items-center justify-between gap-3 px-4 py-2 text-xs hover:bg-zinc-800/40"
                        >
                          <div className="flex min-w-0 items-center gap-2.5">
                            {entry.isDir ? (
                              <Folder className="h-3.5 w-3.5 shrink-0 text-amber-400/80" />
                            ) : (
                              <File className="h-3.5 w-3.5 shrink-0 text-zinc-400" />
                            )}
                            <span className="truncate font-mono text-zinc-200">{entry.name}</span>
                          </div>
                          <div className="flex shrink-0 items-center gap-2">
                            {!entry.isDir && (
                              <span className="font-mono text-[11px] text-zinc-500">
                                {formatBytes(entry.size)}
                              </span>
                            )}
                            {canInlinePreview && (
                              <button
                                type="button"
                                onClick={() => setPreviewArchiveEntry(entry)}
                                className="rounded-md border border-zinc-700 bg-zinc-800 px-2 py-0.5 text-[11px] text-zinc-200 hover:bg-zinc-700"
                              >
                                Peek
                              </button>
                            )}
                            {!entry.isDir && (
                              <a
                                href={archiveEntryUrl(file.path, entry.name, true)}
                                title="Download entry"
                                className="rounded-md p-1 text-zinc-400 hover:bg-zinc-800 hover:text-zinc-100"
                              >
                                <Download className="h-3.5 w-3.5" />
                              </a>
                            )}
                          </div>
                        </div>
                      );
                    })
                  )}
                </div>
              )}
            </div>
          </div>
        );

      case 'markdown':
      case 'text':
        return (
          <div className="flex h-full w-full justify-center overflow-hidden p-3 sm:p-6">
            <div className="flex h-full w-full max-w-4xl flex-col overflow-hidden rounded-2xl border border-zinc-800 bg-zinc-900/95 shadow-2xl">
              <div className="flex items-center justify-between border-b border-zinc-800 px-4 py-2 text-xs text-zinc-400">
                <div className="flex items-center gap-2">
                  <span className="font-mono uppercase">{file.ext || 'text'}</span>
                  <span>·</span>
                  <span>{formatBytes(file.size)}</span>
                  {textData?.truncated && (
                    <span className="rounded bg-amber-500/15 px-1.5 py-0.5 text-amber-300">
                      Preview truncated at 1 MB
                    </span>
                  )}
                  {editingText && (
                    <span className="rounded bg-indigo-500/20 px-1.5 py-0.5 text-indigo-200">
                      Editing (Ctrl+S to save)
                    </span>
                  )}
                </div>
                <div className="flex items-center gap-1.5">
                  {editingText ? (
                    <>
                      <button
                        type="button"
                        disabled={busyAction === 'saveText'}
                        onClick={() => void handleSaveText()}
                        className="flex items-center gap-1 rounded-md bg-indigo-600 px-2.5 py-1 text-[11px] font-medium text-white hover:bg-indigo-500 disabled:opacity-50"
                      >
                        <Save className="h-3 w-3" />
                        {busyAction === 'saveText' ? 'Saving...' : 'Save'}
                      </button>
                      <button
                        type="button"
                        onClick={() => setEditingText(false)}
                        className="rounded-md px-2 py-1 text-[11px] text-zinc-400 hover:bg-zinc-800 hover:text-zinc-200"
                      >
                        Cancel
                      </button>
                    </>
                  ) : (
                    <>
                      {!readOnly && editMode && textData && !textData.truncated && (
                        <button
                          type="button"
                          onClick={() => {
                            setDraftText(textData.content);
                            setEditingText(true);
                          }}
                          className="flex items-center gap-1 rounded-md border border-indigo-500/40 bg-indigo-500/15 px-2 py-1 text-[11px] font-medium text-indigo-200 hover:bg-indigo-500/25"
                        >
                          <FileEdit className="h-3 w-3" />
                          Edit text
                        </button>
                      )}
                      {file.category === 'markdown' && (
                        <button
                          type="button"
                          onClick={() => setShowRawMd((v) => !v)}
                          className="rounded-md border border-zinc-700 bg-zinc-800 px-2 py-1 text-[11px] text-zinc-200 hover:bg-zinc-700"
                        >
                          {showRawMd ? 'Rendered' : 'Raw'}
                        </button>
                      )}
                      {(file.category === 'text' || showRawMd) && (
                        <button
                          type="button"
                          onClick={() => setWrapLines((w) => !w)}
                          title="Toggle word wrap"
                          className={`rounded-md p-1 ${
                            wrapLines
                              ? 'bg-zinc-700 text-zinc-100'
                              : 'text-zinc-400 hover:bg-zinc-800'
                          }`}
                        >
                          <WrapText className="h-3.5 w-3.5" />
                        </button>
                      )}
                      {textData && (
                        <button
                          type="button"
                          onClick={() => {
                            void navigator.clipboard.writeText(textData.content);
                            setCopied(true);
                            setTimeout(() => setCopied(false), 1500);
                          }}
                          title="Copy text"
                          className="rounded-md p-1 text-zinc-400 hover:bg-zinc-800 hover:text-zinc-100"
                        >
                          {copied ? (
                            <Check className="h-3.5 w-3.5 text-emerald-400" />
                          ) : (
                            <Copy className="h-3.5 w-3.5" />
                          )}
                        </button>
                      )}
                    </>
                  )}
                </div>
              </div>

              <div className="flex-1 overflow-auto p-5">
                {editingText ? (
                  <textarea
                    value={draftText}
                    onChange={(e) => setDraftText(e.target.value)}
                    spellCheck={false}
                    className="h-full w-full resize-none bg-transparent font-mono text-xs leading-relaxed text-zinc-100 focus:outline-none"
                  />
                ) : textLoading ? (
                  <p className="text-xs text-zinc-500">Loading preview...</p>
                ) : textError ? (
                  <p className="text-xs text-red-400">{textError}</p>
                ) : file.category === 'markdown' && !showRawMd ? (
                  <div
                    className="markdown-body"
                    dangerouslySetInnerHTML={{ __html: renderedMarkdown }}
                  />
                ) : (
                  <pre
                    className={`font-mono text-xs leading-relaxed text-zinc-200 ${
                      wrapLines ? 'whitespace-pre-wrap break-words' : 'whitespace-pre'
                    }`}
                  >
                    {textData?.content ?? ''}
                  </pre>
                )}
              </div>
            </div>
          </div>
        );

      default:
        return (
          <div className="flex h-full w-full items-center justify-center p-6">
            <div className="w-full max-w-md rounded-2xl border border-zinc-800 bg-zinc-900/90 p-7 text-center shadow-2xl">
              <div className="mx-auto mb-4 flex h-16 w-16 items-center justify-center rounded-2xl bg-zinc-800 text-zinc-300">
                <File className="h-8 w-8" />
              </div>
              <p className="break-all text-base font-semibold text-zinc-100">{file.name}</p>
              <dl className="mt-4 space-y-1.5 text-left text-xs text-zinc-400">
                <div className="flex justify-between gap-4">
                  <dt>Folder</dt>
                  <dd className="truncate font-mono text-zinc-200">{file.dir || '/'}</dd>
                </div>
                <div className="flex justify-between gap-4">
                  <dt>Size</dt>
                  <dd className="font-mono text-zinc-200">{formatBytes(file.size)}</dd>
                </div>
                <div className="flex justify-between gap-4">
                  <dt>Type</dt>
                  <dd className="truncate font-mono text-zinc-200">{file.mime}</dd>
                </div>
                <div className="flex justify-between gap-4">
                  <dt>Modified</dt>
                  <dd className="text-zinc-200">{formatDateTime(file.modTime)}</dd>
                </div>
              </dl>
              <a
                href={rawUrl(file.path, file.modTime, true)}
                className="mt-6 inline-flex items-center gap-2 rounded-lg bg-indigo-600 px-4 py-2 text-xs font-medium text-white hover:bg-indigo-500"
              >
                <Download className="h-4 w-4" />
                Download file
              </a>
            </div>
          </div>
        );
    }
  }

  return (
    <div
      className="fixed inset-0 z-40 flex flex-col bg-zinc-950/95 backdrop-blur-md"
      onTouchStart={(e) => {
        if (e.touches.length === 1 && !isZoomed) {
          touchStartRef.current = { x: e.touches[0].clientX, y: e.touches[0].clientY };
        }
      }}
      onTouchEnd={(e) => {
        if (!touchStartRef.current || e.changedTouches.length !== 1 || isZoomed) return;
        const dx = e.changedTouches[0].clientX - touchStartRef.current.x;
        const dy = e.changedTouches[0].clientY - touchStartRef.current.y;
        touchStartRef.current = null;
        if (Math.abs(dx) > 65 && Math.abs(dx) > Math.abs(dy) * 1.4) {
          if (dx < 0 && hasNext) onChangeIndex(currentIndex + 1);
          if (dx > 0 && hasPrev) onChangeIndex(currentIndex - 1);
        }
      }}
    >
      {/* Top viewer header */}
      <div className="flex shrink-0 items-center justify-between gap-3 border-b border-zinc-800/80 bg-zinc-950/90 px-3 py-2.5 sm:px-5">
        <div className="flex min-w-0 items-center gap-2.5">
          <span className="shrink-0 rounded-md bg-zinc-800 px-2 py-0.5 font-mono text-[11px] text-zinc-300">
            {currentIndex + 1} / {files.length}
          </span>
          <div className="min-w-0">
            <p title={file.name} className="truncate text-sm font-medium text-zinc-100">
              {file.name}
            </p>
            <p
              title={`${file.path} · ${formatBytes(file.size)}`}
              className="truncate text-[11px] text-zinc-500 font-mono"
            >
              {file.dir || '/'} · {formatBytes(file.size)}
              {file.needsPreview && ' · JPEG preview'}
            </p>
          </div>
        </div>

        <div className="flex shrink-0 items-center gap-1.5">
          {/* Slideshow control */}
          <div className="hidden sm:flex items-center rounded-lg border border-zinc-800 bg-zinc-900">
            <button
              type="button"
              onClick={() => setSlideshowOn((v) => !v)}
              title={slideshowOn ? 'Pause slideshow' : 'Start slideshow'}
              className={`flex items-center gap-1 rounded-l-lg px-2 py-1.5 text-xs transition ${
                slideshowOn
                  ? 'bg-indigo-500/20 text-indigo-200'
                  : 'text-zinc-300 hover:bg-zinc-800'
              }`}
            >
              {slideshowOn ? <Pause className="h-3.5 w-3.5" /> : <Play className="h-3.5 w-3.5" />}
            </button>
            <select
              value={slideshowSec}
              onChange={(e) => setSlideshowSec(Number(e.target.value))}
              title="Slideshow interval"
              className="bg-transparent pr-1.5 py-1 text-[11px] text-zinc-400 focus:outline-none"
            >
              <option value={2} className="bg-zinc-900">2s</option>
              <option value={4} className="bg-zinc-900">4s</option>
              <option value={8} className="bg-zinc-900">8s</option>
            </select>
          </div>

          {file.category === 'video' && (
            <button
              type="button"
              onClick={toggleVideoAutoplay}
              title="Automatically start playing videos when opened or navigating"
              className={`flex items-center gap-1.5 rounded-lg border px-2.5 py-1.5 text-xs font-medium transition ${
                videoAutoplay
                  ? 'border-indigo-500/60 bg-indigo-500/20 text-indigo-200'
                  : 'border-zinc-800 bg-zinc-900 text-zinc-300 hover:border-zinc-700 hover:text-white'
              }`}
            >
              <Play className="h-3.5 w-3.5" />
              <span>Autoplay</span>
              <span
                className={`inline-block h-1.5 w-1.5 rounded-full ${
                  videoAutoplay ? 'bg-indigo-400' : 'bg-zinc-600'
                }`}
              />
            </button>
          )}

          {file.category === 'image' && (
            <div className="flex items-center rounded-lg border border-zinc-800 bg-zinc-900">
              <button
                type="button"
                onClick={() => stepZoom(-1)}
                title="Zoom out (-)"
                className="rounded-l-lg p-1.5 text-zinc-300 hover:bg-zinc-800 hover:text-white"
              >
                <ZoomOut className="h-4 w-4" />
              </button>
              <button
                type="button"
                onClick={toggleFitOr100}
                title="Toggle Fit / 100% (or press 0 to Fit)"
                className={`px-2 py-1 font-mono text-[11px] transition hover:bg-zinc-800 ${
                  isZoomed ? 'text-indigo-300' : 'text-zinc-300'
                }`}
              >
                {zoomScale === 'fit' ? 'Fit' : `${Math.round(zoomScale * 100)}%`}
              </button>
              <button
                type="button"
                onClick={() => stepZoom(1)}
                title="Zoom in (+)"
                className="rounded-r-lg p-1.5 text-zinc-300 hover:bg-zinc-800 hover:text-white"
              >
                <ZoomIn className="h-4 w-4" />
              </button>
            </div>
          )}

          {/* Edit Mode toggle */}
          {!readOnly && (
            <button
              type="button"
              onClick={() => setEditMode((v) => !v)}
              title="Toggle Edit Mode (E)"
              className={`flex items-center gap-1.5 rounded-lg border px-3 py-1.5 text-xs font-medium transition ${
                editMode
                  ? 'border-amber-500/60 bg-amber-500/20 text-amber-200'
                  : 'border-zinc-700 bg-zinc-900 text-zinc-200 hover:border-zinc-600 hover:bg-zinc-800'
              }`}
            >
              <SlidersHorizontal className="h-3.5 w-3.5" />
              <span>Edit</span>
            </button>
          )}

          {/* Share Link button */}
          <div className="relative">
            <button
              type="button"
              onClick={() => setShareOpen((v) => !v)}
              title="Create expiring read-only share link"
              className={`rounded-lg border p-1.5 transition ${
                shareOpen
                  ? 'border-indigo-500/60 bg-indigo-500/20 text-indigo-200'
                  : 'border-zinc-800 bg-zinc-900 text-zinc-300 hover:bg-zinc-800 hover:text-white'
              }`}
            >
              <Share2 className="h-4 w-4" />
            </button>

            {shareOpen && (
              <div
                onClick={(e) => e.stopPropagation()}
                className="absolute right-0 top-10 z-50 w-80 rounded-2xl border border-zinc-700 bg-zinc-900/98 p-3.5 shadow-2xl backdrop-blur-md text-xs"
              >
                <div className="mb-2.5 flex items-center justify-between">
                  <span className="flex items-center gap-1.5 font-semibold text-zinc-100">
                    <Link2 className="h-3.5 w-3.5 text-indigo-400" />
                    Read-only Share Link
                  </span>
                  <button
                    type="button"
                    onClick={() => setShareOpen(false)}
                    className="rounded p-0.5 text-zinc-400 hover:bg-zinc-800 hover:text-zinc-100"
                  >
                    <X className="h-3.5 w-3.5" />
                  </button>
                </div>

                <div className="space-y-1.5">
                  <div className="flex items-center gap-1.5">
                    <select
                      value={shareExpiryHours}
                      onChange={(e) => setShareExpiryHours(Number(e.target.value))}
                      className="flex-1 rounded-lg border border-zinc-700 bg-zinc-950 px-2 py-1.5 text-xs text-zinc-200 focus:border-indigo-500 focus:outline-none"
                    >
                      <option value={24}>Expires in 24 hours</option>
                      <option value={168}>Expires in 7 days</option>
                      <option value={720}>Expires in 30 days</option>
                      <option value={0}>Never expires</option>
                    </select>
                    <button
                      type="button"
                      disabled={shareLoading}
                      onClick={() => void handleCreateShare()}
                      className="rounded-lg bg-indigo-600 px-3 py-1.5 font-medium text-white hover:bg-indigo-500 disabled:opacity-50"
                    >
                      Create
                    </button>
                  </div>
                  <input
                    type="password"
                    value={sharePassword}
                    onChange={(e) => setSharePassword(e.target.value)}
                    placeholder="Optional password..."
                    className="w-full rounded-lg border border-zinc-800 bg-zinc-950 px-2.5 py-1.5 text-xs text-zinc-100 placeholder-zinc-500 focus:border-indigo-500 focus:outline-none"
                  />
                </div>

                {fileShares.length > 0 && (
                  <div className="mt-3 space-y-1.5 border-t border-zinc-800 pt-2.5 max-h-48 overflow-y-auto">
                    <p className="text-[10px] font-medium uppercase tracking-wider text-zinc-500">
                      Active links ({fileShares.length})
                    </p>
                    {fileShares.map((s) => {
                      const fullUrl = `${window.location.origin}/s/${s.token}`;
                      return (
                        <div
                          key={s.token}
                          className="flex items-center justify-between gap-1.5 rounded-lg border border-zinc-800 bg-zinc-950/70 px-2 py-1.5"
                        >
                          <div className="min-w-0 flex-1">
                            <p title={fullUrl} className="truncate font-mono text-[11px] text-indigo-300">
                              /s/{s.token.slice(0, 12)}…{s.hasPassword ? ' 🔒' : ''}
                            </p>
                            <p className="text-[10px] text-zinc-500">
                              {s.expiresAt ? `Exp: ${formatDateTime(s.expiresAt)}` : 'No expiry'}
                            </p>
                          </div>
                          <button
                            type="button"
                            title="Copy link"
                            onClick={() => {
                              void navigator.clipboard.writeText(fullUrl);
                              onNotify('Link copied');
                            }}
                            className="rounded p-1 text-zinc-400 hover:bg-zinc-800 hover:text-zinc-100"
                          >
                            <Copy className="h-3.5 w-3.5" />
                          </button>
                          <a
                            href={fullUrl}
                            target="_blank"
                            rel="noreferrer"
                            title="Open link in new tab"
                            className="rounded p-1 text-zinc-400 hover:bg-zinc-800 hover:text-zinc-100"
                          >
                            <ExternalLink className="h-3.5 w-3.5" />
                          </a>
                          <button
                            type="button"
                            title="Revoke link"
                            onClick={() => void handleRevokeShare(s.token)}
                            className="rounded p-1 text-zinc-400 hover:bg-red-500/20 hover:text-red-300"
                          >
                            <Trash2 className="h-3.5 w-3.5" />
                          </button>
                        </div>
                      );
                    })}
                  </div>
                )}
              </div>
            )}
          </div>

          {/* Info / Metadata drawer toggle */}
          <button
            type="button"
            onClick={() => setInfoOpen((v) => !v)}
            title="File info & metadata (I)"
            className={`rounded-lg border p-1.5 transition ${
              infoOpen
                ? 'border-indigo-500/60 bg-indigo-500/20 text-indigo-200'
                : 'border-zinc-800 bg-zinc-900 text-zinc-300 hover:bg-zinc-800 hover:text-white'
            }`}
          >
            <Info className="h-4 w-4" />
          </button>

          <a
            href={rawUrl(file.path, file.modTime, true)}
            title="Download original"
            className="rounded-lg border border-zinc-800 bg-zinc-900 p-1.5 text-zinc-300 hover:bg-zinc-800 hover:text-white"
          >
            <Download className="h-4 w-4" />
          </a>

          <button
            type="button"
            onClick={onClose}
            title="Close (Esc)"
            className="rounded-lg border border-zinc-800 bg-zinc-900 p-1.5 text-zinc-300 hover:bg-zinc-800 hover:text-white"
          >
            <X className="h-4 w-4" />
          </button>
        </div>
      </div>

      {/* Main stage + optional Info Drawer */}
      <div className="relative flex flex-1 overflow-hidden">
        <div className="relative flex-1 overflow-hidden">
          {renderStage()}

          {hasPrev && (
            <button
              type="button"
              onClick={() => onChangeIndex(currentIndex - 1)}
              title="Previous (←)"
              className="absolute left-3 top-1/2 z-20 -translate-y-1/2 rounded-full border border-zinc-700/80 bg-zinc-900/80 p-2.5 text-zinc-200 shadow-lg backdrop-blur-xs transition hover:bg-zinc-800 hover:text-white"
            >
              <ChevronLeft className="h-5 w-5" />
            </button>
          )}

          {hasNext && (
            <button
              type="button"
              onClick={() => onChangeIndex(currentIndex + 1)}
              title="Next (→)"
              className="absolute right-3 top-1/2 z-20 -translate-y-1/2 rounded-full border border-zinc-700/80 bg-zinc-900/80 p-2.5 text-zinc-200 shadow-lg backdrop-blur-xs transition hover:bg-zinc-800 hover:text-white"
            >
              <ChevronRight className="h-5 w-5" />
            </button>
          )}

        {/* Pop-out Edit Mode Floating Bar + Quick-Move Slots (1-5) */}
        {editMode && !readOnly && !editingText && (
          <div className="absolute bottom-4 left-1/2 z-30 flex -translate-x-1/2 flex-col items-center gap-2 max-w-[95vw]">
            {/* Quick-move slot configurator popover */}
            {editingSlots && (
              <div className="w-80 rounded-2xl border border-zinc-700 bg-zinc-900/98 p-3 shadow-2xl backdrop-blur-md">
                <div className="mb-2 flex items-center justify-between">
                  <span className="text-xs font-semibold text-zinc-200">
                    Pin Quick-Move Folders (Keys 1–5)
                  </span>
                  <button
                    type="button"
                    onClick={() => setEditingSlots(false)}
                    className="rounded p-0.5 text-zinc-400 hover:bg-zinc-800 hover:text-zinc-100"
                  >
                    <X className="h-3.5 w-3.5" />
                  </button>
                </div>
                <div className="space-y-1.5">
                  {[0, 1, 2, 3, 4].map((idx) => (
                    <div key={idx} className="flex items-center gap-2">
                      <span className="flex h-5 w-5 shrink-0 items-center justify-center rounded bg-zinc-800 font-mono text-[10px] text-amber-300">
                        {idx + 1}
                      </span>
                      <select
                        value={quickSlots[idx]}
                        onChange={(e) => updateQuickSlot(idx, e.target.value)}
                        className="flex-1 rounded-lg border border-zinc-800 bg-zinc-950 px-2 py-1 text-xs font-mono text-zinc-200 focus:border-indigo-500 focus:outline-none"
                      >
                        <option value="">— unassigned —</option>
                        {allDirs.map((d) => (
                          <option key={d || '__root__'} value={d === '' ? '/' : d}>
                            {d === '' ? '/ (root)' : d}
                          </option>
                        ))}
                      </select>
                    </div>
                  ))}
                </div>
              </div>
            )}

            {/* Quick-move slot pills */}
            <div className="flex flex-wrap items-center justify-center gap-1">
              {quickSlots.map((slotDir, idx) =>
                slotDir ? (
                  <button
                    key={idx}
                    type="button"
                    disabled={!!busyAction}
                    onClick={() => void triggerQuickMove(idx)}
                    title={`Press ${idx + 1} to move directly to ${slotDir}`}
                    className="flex items-center gap-1 rounded-full border border-zinc-700/80 bg-zinc-900/90 px-2.5 py-0.5 text-[11px] text-zinc-200 shadow hover:border-emerald-500/50 hover:bg-emerald-500/15 disabled:opacity-40"
                  >
                    <span className="font-mono text-[10px] text-amber-300">{idx + 1}</span>
                    <span className="max-w-[110px] truncate font-mono">{slotDir}</span>
                  </button>
                ) : null
              )}
              <button
                type="button"
                onClick={() => setEditingSlots((v) => !v)}
                title="Configure quick-move slots (keys 1-5)"
                className="flex items-center gap-1 rounded-full border border-zinc-800 bg-zinc-900/85 px-2 py-0.5 text-[10px] text-zinc-400 hover:border-zinc-600 hover:text-zinc-200"
              >
                <Pin className="h-2.5 w-2.5" />
                {quickSlots.some(Boolean) ? 'Edit pins' : 'Pin quick-move (1–5)'}
              </button>
            </div>

            {/* Main Edit Bar */}
            <div className="flex flex-wrap items-center justify-center gap-1.5 rounded-2xl border border-amber-500/35 bg-zinc-900/95 px-3 py-2 shadow-2xl backdrop-blur-md">
              {renaming ? (
                <form
                  onSubmit={(e) => {
                    e.preventDefault();
                    void submitRename();
                  }}
                  className="flex items-center gap-1.5"
                >
                  <input
                    ref={renameInputRef}
                    type="text"
                    value={renameValue}
                    onChange={(e) => setRenameValue(e.target.value)}
                    disabled={busyAction === 'rename'}
                    className="w-56 sm:w-72 rounded-lg border border-indigo-500 bg-zinc-950 px-2.5 py-1.5 text-xs text-zinc-100 focus:outline-none"
                  />
                  <button
                    type="submit"
                    disabled={busyAction === 'rename'}
                    className="rounded-lg bg-indigo-600 px-2.5 py-1.5 text-xs font-medium text-white hover:bg-indigo-500 disabled:opacity-50"
                  >
                    Save
                  </button>
                  <button
                    type="button"
                    onClick={() => setRenaming(false)}
                    className="rounded-lg px-2 py-1.5 text-xs text-zinc-400 hover:bg-zinc-800 hover:text-zinc-200"
                  >
                    Cancel
                  </button>
                </form>
              ) : (
                <>
                  <button
                    type="button"
                    disabled={!!busyAction}
                    onClick={startRename}
                    title="Rename (R)"
                    className="flex items-center gap-1.5 rounded-xl px-3 py-1.5 text-xs font-medium text-zinc-200 hover:bg-zinc-800 disabled:opacity-50"
                  >
                    <Pencil className="h-3.5 w-3.5 text-indigo-400" />
                    Rename
                    <kbd className="hidden sm:inline rounded bg-zinc-800 px-1 text-[10px] text-zinc-500">R</kbd>
                  </button>

                  {file.rotatable && (
                    <>
                      <div className="h-4 w-px bg-zinc-800" />
                      <button
                        type="button"
                        disabled={!!busyAction}
                        onClick={() => void handleRotate('ccw')}
                        title="Rotate 90° left ([)"
                        className="flex items-center gap-1.5 rounded-xl px-2.5 py-1.5 text-xs font-medium text-zinc-200 hover:bg-zinc-800 disabled:opacity-50"
                      >
                        <RotateCcw className="h-3.5 w-3.5 text-sky-400" />
                        <span className="hidden sm:inline">Rotate L</span>
                        <kbd className="hidden md:inline rounded bg-zinc-800 px-1 text-[10px] text-zinc-500">[</kbd>
                      </button>
                      <button
                        type="button"
                        disabled={!!busyAction}
                        onClick={() => void handleRotate('cw')}
                        title="Rotate 90° right (])"
                        className="flex items-center gap-1.5 rounded-xl px-2.5 py-1.5 text-xs font-medium text-zinc-200 hover:bg-zinc-800 disabled:opacity-50"
                      >
                        <RotateCw className="h-3.5 w-3.5 text-sky-400" />
                        <span className="hidden sm:inline">Rotate R</span>
                        <kbd className="hidden md:inline rounded bg-zinc-800 px-1 text-[10px] text-zinc-500">]</kbd>
                      </button>
                    </>
                  )}

                  <div className="h-4 w-px bg-zinc-800" />
                  <button
                    type="button"
                    disabled={!!busyAction}
                    onClick={() => onRequestMove(file)}
                    title="Move to folder (M)"
                    className="flex items-center gap-1.5 rounded-xl px-3 py-1.5 text-xs font-medium text-zinc-200 hover:bg-zinc-800 disabled:opacity-50"
                  >
                    <FolderInput className="h-3.5 w-3.5 text-emerald-400" />
                    Move
                    <kbd className="hidden sm:inline rounded bg-zinc-800 px-1 text-[10px] text-zinc-500">M</kbd>
                  </button>

                  <div className="h-4 w-px bg-zinc-800" />
                  <button
                    type="button"
                    disabled={!!busyAction}
                    onClick={() => void handleDelete()}
                    title="Delete / Trash (Del)"
                    className={`flex items-center gap-1.5 rounded-xl px-3 py-1.5 text-xs font-medium transition disabled:opacity-50 ${
                      confirmPermDelete
                        ? 'bg-red-600 text-white hover:bg-red-500'
                        : 'text-red-300 hover:bg-red-500/15 hover:text-red-200'
                    }`}
                  >
                    <Trash2 className="h-3.5 w-3.5" />
                    {confirmPermDelete
                      ? 'Confirm Delete?'
                      : deleteMode === 'permanent'
                        ? 'Delete'
                        : 'Trash'}
                  </button>
                </>
              )}
            </div>
          </div>
        )}
        </div>

        {/* Slide-out Info / Metadata Drawer */}
        {infoOpen && (
          <aside className="w-72 sm:w-80 shrink-0 border-l border-zinc-800 bg-zinc-900/95 p-4 overflow-y-auto text-xs space-y-4">
            <div className="flex items-center justify-between border-b border-zinc-800 pb-2.5">
              <span className="flex items-center gap-1.5 font-semibold text-zinc-100">
                <Info className="h-4 w-4 text-indigo-400" />
                File Info
              </span>
              <button
                type="button"
                onClick={() => setInfoOpen(false)}
                className="rounded p-1 text-zinc-400 hover:bg-zinc-800 hover:text-zinc-100"
              >
                <X className="h-3.5 w-3.5" />
              </button>
            </div>

            <dl className="space-y-2.5">
              <div>
                <dt className="text-[10px] uppercase tracking-wider text-zinc-500">Name</dt>
                <dd className="mt-0.5 break-all font-medium text-zinc-100">{file.name}</dd>
              </div>
              <div>
                <dt className="flex items-center justify-between text-[10px] uppercase tracking-wider text-zinc-500">
                  <span>Path</span>
                  <button
                    type="button"
                    onClick={() => {
                      void navigator.clipboard.writeText(`/${file.path}`);
                      onNotify('Path copied');
                    }}
                    className="text-indigo-400 hover:text-indigo-300 normal-case"
                  >
                    Copy
                  </button>
                </dt>
                <dd className="mt-0.5 break-all font-mono text-[11px] text-zinc-300">
                  /{file.path}
                </dd>
              </div>

              <div className="grid grid-cols-2 gap-2">
                <div>
                  <dt className="text-[10px] uppercase tracking-wider text-zinc-500">Size</dt>
                  <dd
                    title={`${file.size.toLocaleString()} bytes`}
                    className="mt-0.5 font-mono text-zinc-200"
                  >
                    {formatBytes(file.size)}
                  </dd>
                </div>
                <div>
                  <dt className="text-[10px] uppercase tracking-wider text-zinc-500">Category</dt>
                  <dd className="mt-0.5 capitalize text-zinc-200">{file.category}</dd>
                </div>
              </div>

              <div>
                <dt className="text-[10px] uppercase tracking-wider text-zinc-500">MIME Type</dt>
                <dd className="mt-0.5 break-all font-mono text-[11px] text-zinc-300">{file.mime}</dd>
              </div>

              <div>
                <dt className="text-[10px] uppercase tracking-wider text-zinc-500">Modified</dt>
                <dd className="mt-0.5 text-zinc-200">{formatDateTime(file.modTime)}</dd>
              </div>

              {metaLoading ? (
                <p className="text-[11px] text-zinc-500 pt-1">Reading media metadata...</p>
              ) : (
                metaData && (
                  <>
                    {metaData.width && metaData.height ? (
                      <div>
                        <dt className="text-[10px] uppercase tracking-wider text-zinc-500">
                          Dimensions
                        </dt>
                        <dd className="mt-0.5 font-mono text-zinc-200">
                          {metaData.width} × {metaData.height} px
                        </dd>
                      </div>
                    ) : null}

                    {metaData.durationSec ? (
                      <div>
                        <dt className="text-[10px] uppercase tracking-wider text-zinc-500">
                          Duration
                        </dt>
                        <dd className="mt-0.5 font-mono text-zinc-200">
                          {Math.floor(metaData.durationSec / 60)}:
                          {String(Math.floor(metaData.durationSec % 60)).padStart(2, '0')}
                          {metaData.fps ? ` · ${metaData.fps}` : ''}
                        </dd>
                      </div>
                    ) : null}

                    {(metaData.videoCodec || metaData.audioCodec) && (
                      <div>
                        <dt className="text-[10px] uppercase tracking-wider text-zinc-500">
                          Codecs
                        </dt>
                        <dd className="mt-0.5 font-mono text-zinc-200">
                          {[metaData.videoCodec, metaData.audioCodec].filter(Boolean).join(' / ')}
                          {metaData.bitrate
                            ? ` · ${Math.round(metaData.bitrate / 1000)} kbps`
                            : ''}
                        </dd>
                      </div>
                    )}

                    {(metaData.cameraMake || metaData.cameraModel) && (
                      <div>
                        <dt className="text-[10px] uppercase tracking-wider text-zinc-500">
                          Camera (EXIF)
                        </dt>
                        <dd className="mt-0.5 text-zinc-200">
                          {[metaData.cameraMake, metaData.cameraModel].filter(Boolean).join(' ')}
                        </dd>
                      </div>
                    )}

                    {metaData.dateTaken && (
                      <div>
                        <dt className="text-[10px] uppercase tracking-wider text-zinc-500">
                          Date Taken (EXIF)
                        </dt>
                        <dd className="mt-0.5 font-mono text-zinc-200">{metaData.dateTaken}</dd>
                      </div>
                    )}
                  </>
                )
              )}

              <div className="border-t border-zinc-800 pt-3">
                <dt className="flex items-center justify-between text-[10px] uppercase tracking-wider text-zinc-500">
                  <span>SHA-256 Checksum</span>
                  {metaData?.sha256 && (
                    <button
                      type="button"
                      onClick={() => {
                        void navigator.clipboard.writeText(metaData.sha256!);
                        onNotify('SHA-256 copied');
                      }}
                      className="text-indigo-400 hover:text-indigo-300 normal-case"
                    >
                      Copy
                    </button>
                  )}
                </dt>
                {metaData?.sha256 ? (
                  <dd className="mt-1 break-all rounded bg-zinc-950 p-2 font-mono text-[10px] text-zinc-300">
                    {metaData.sha256}
                  </dd>
                ) : (
                  <button
                    type="button"
                    disabled={hashing}
                    onClick={() => void handleComputeHash()}
                    className="mt-1.5 flex w-full items-center justify-center gap-1.5 rounded-lg border border-zinc-700 bg-zinc-800/80 px-2.5 py-1.5 text-[11px] font-medium text-zinc-200 hover:bg-zinc-700 disabled:opacity-50"
                  >
                    <Hash className="h-3.5 w-3.5 text-indigo-400" />
                    {hashing ? 'Computing...' : 'Compute SHA-256'}
                  </button>
                )}
              </div>
            </dl>
          </aside>
        )}
      </div>
    </div>
  );
}
