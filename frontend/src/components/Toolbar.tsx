import {
  ArrowDownAZ,
  ArrowUpAZ,
  CheckSquare,
  ChevronRight,
  FolderPlus,
  LayoutGrid,
  Layers,
  List,
  Lock,
  LogOut,
  Menu,
  Search,
  Shuffle,
  Upload,
  X,
} from 'lucide-react';
import {
  ALL_FILTER_BUCKETS,
  type FilterBucket,
  type FilterType,
  type SortBy,
  type SortOrder,
  type ViewMode,
} from '../types';

interface ToolbarProps {
  currentPath: string;
  onNavigate: (path: string) => void;
  recursive: boolean;
  onToggleRecursive: () => void;
  selectedTypes: FilterBucket[];
  onToggleAllTypes: () => void;
  onToggleType: (t: FilterBucket) => void;
  counts: Record<FilterType, number>;
  hasMore?: boolean;
  search: string;
  onSearch: (q: string) => void;
  sortBy: SortBy;
  onSortBy: (s: SortBy) => void;
  sortOrder: SortOrder;
  onToggleSortOrder: () => void;
  onReshuffle: () => void;
  viewMode: ViewMode;
  onViewMode: (m: ViewMode) => void;
  selectMode: boolean;
  onToggleSelectMode: () => void;
  onOpenMobileMenu: () => void;
  onCreateFolder: () => void;
  onUploadClick: () => void;
  uploading: boolean;
  readOnly: boolean;
  multiMount?: boolean;
  mountLabels?: Record<string, string>;
  authEnabled: boolean;
  username: string;
  onLogout: () => void;
}

const BUCKET_TABS: Array<{ id: FilterBucket; label: string }> = [
  { id: 'folder', label: 'Folders' },
  { id: 'image', label: 'Images' },
  { id: 'video', label: 'Video' },
  { id: 'audio', label: 'Audio' },
  { id: 'doc', label: 'Docs' },
  { id: 'other', label: 'Other' },
];

export function Toolbar({
  currentPath,
  onNavigate,
  recursive,
  onToggleRecursive,
  selectedTypes,
  onToggleAllTypes,
  onToggleType,
  counts,
  hasMore,
  search,
  onSearch,
  sortBy,
  onSortBy,
  sortOrder,
  onToggleSortOrder,
  onReshuffle,
  viewMode,
  onViewMode,
  selectMode,
  onToggleSelectMode,
  onOpenMobileMenu,
  onCreateFolder,
  onUploadClick,
  uploading,
  readOnly,
  multiMount,
  mountLabels,
  authEnabled,
  username,
  onLogout,
}: ToolbarProps) {
  const segments = currentPath ? currentPath.split('/') : [];
  const allSelected = selectedTypes.length === ALL_FILTER_BUCKETS.length;

  return (
    <header className="shrink-0 border-b border-zinc-800/90 bg-zinc-950/90 backdrop-blur-md">
      {/* Row 1: Breadcrumbs + primary actions */}
      <div className="flex flex-wrap items-center gap-2 px-3 py-2.5 sm:px-4">
        <button
          type="button"
          onClick={onOpenMobileMenu}
          className="rounded-lg p-1.5 text-zinc-400 hover:bg-zinc-800 hover:text-zinc-100 lg:hidden"
          title="Folders"
        >
          <Menu className="h-5 w-5" />
        </button>

        {/* Breadcrumbs */}
        <nav className="flex min-w-0 flex-1 items-center gap-1 overflow-x-auto text-sm">
          <button
            type="button"
            title={multiMount ? 'Mounts (/)' : 'Mounted Volume (/)'}
            onClick={() => onNavigate('')}
            className={`shrink-0 rounded-md px-2 py-1 transition ${
              currentPath === ''
                ? 'bg-zinc-800 font-medium text-zinc-100'
                : 'text-zinc-400 hover:bg-zinc-800/70 hover:text-zinc-100'
            }`}
          >
            /
          </button>
          {segments.map((seg, idx) => {
            const segPath = segments.slice(0, idx + 1).join('/');
            const isLast = idx === segments.length - 1;
            const label = idx === 0 && mountLabels?.[seg] ? mountLabels[seg] : seg;
            return (
              <div key={segPath} className="flex shrink-0 items-center gap-1">
                <ChevronRight className="h-3.5 w-3.5 text-zinc-600" />
                <button
                  type="button"
                  title={`${label} (/${segPath})`}
                  onClick={() => onNavigate(segPath)}
                  className={`max-w-[200px] truncate rounded-md px-2 py-1 transition ${
                    isLast
                      ? 'bg-zinc-800 font-medium text-zinc-100'
                      : 'text-zinc-400 hover:bg-zinc-800/70 hover:text-zinc-100'
                  }`}
                >
                  {label}
                </button>
              </div>
            );
          })}
        </nav>

        {/* Prominent Recursive Toggle */}
        <button
          type="button"
          onClick={onToggleRecursive}
          title="Show items from all nested subfolders inside the current folder"
          className={`flex items-center gap-1.5 rounded-lg border px-3 py-1.5 text-xs font-medium transition ${
            recursive
              ? 'border-indigo-500/60 bg-indigo-500/20 text-indigo-200 shadow-sm shadow-indigo-950/50'
              : 'border-zinc-700/80 bg-zinc-900 text-zinc-300 hover:border-zinc-600 hover:text-zinc-100'
          }`}
        >
          <Layers className="h-3.5 w-3.5" />
          <span>Recursive</span>
          <span
            className={`ml-0.5 inline-block h-2 w-2 rounded-full ${
              recursive ? 'bg-indigo-400' : 'bg-zinc-600'
            }`}
          />
        </button>

        {readOnly ? (
          <span
            title="Read-only access (global READ_ONLY or account view-only permission)"
            className="flex items-center gap-1 rounded-lg border border-amber-500/35 bg-amber-500/10 px-2.5 py-1.5 text-xs font-medium text-amber-200"
          >
            <Lock className="h-3 w-3" />
            Read-only
          </span>
        ) : (
          <>
            {/* Batch select toggle */}
            <button
              type="button"
              onClick={onToggleSelectMode}
              title="Toggle multi-select checkboxes for batch Rename / Move / Delete"
              className={`flex items-center gap-1.5 rounded-lg border px-2.5 py-1.5 text-xs font-medium transition ${
                selectMode
                  ? 'border-emerald-500/50 bg-emerald-500/15 text-emerald-200'
                  : 'border-zinc-800 bg-zinc-900 text-zinc-300 hover:border-zinc-700 hover:text-zinc-100'
              }`}
            >
              <CheckSquare className="h-3.5 w-3.5" />
              <span className="hidden sm:inline">Select</span>
            </button>

            {!(multiMount && currentPath === '') && (
              <>
                <button
                  type="button"
                  disabled={uploading}
                  onClick={onUploadClick}
                  title="Upload files to current folder (or drag & drop anywhere)"
                  className="flex items-center gap-1 rounded-lg border border-zinc-800 bg-zinc-900 px-2 py-1.5 text-xs text-zinc-300 hover:border-zinc-700 hover:text-zinc-100 disabled:opacity-50"
                >
                  <Upload className="h-3.5 w-3.5" />
                  <span className="hidden md:inline">{uploading ? 'Uploading...' : 'Upload'}</span>
                </button>

                <button
                  type="button"
                  onClick={onCreateFolder}
                  title="New subfolder here"
                  className="rounded-lg border border-zinc-800 bg-zinc-900 p-1.5 text-zinc-300 hover:border-zinc-700 hover:text-zinc-100"
                >
                  <FolderPlus className="h-4 w-4" />
                </button>
              </>
            )}
          </>
        )}

        {/* View Mode toggle */}
        <div className="flex rounded-lg border border-zinc-800 bg-zinc-900 p-0.5">
          <button
            type="button"
            onClick={() => onViewMode('grid')}
            title="Grid view"
            className={`rounded-md p-1 transition ${
              viewMode === 'grid'
                ? 'bg-zinc-700 text-zinc-100'
                : 'text-zinc-400 hover:text-zinc-200'
            }`}
          >
            <LayoutGrid className="h-3.5 w-3.5" />
          </button>
          <button
            type="button"
            onClick={() => onViewMode('list')}
            title="List view"
            className={`rounded-md p-1 transition ${
              viewMode === 'list'
                ? 'bg-zinc-700 text-zinc-100'
                : 'text-zinc-400 hover:text-zinc-200'
            }`}
          >
            <List className="h-3.5 w-3.5" />
          </button>
        </div>

        {authEnabled && (
          <button
            type="button"
            onClick={onLogout}
            title={`Sign out (${username})`}
            className="flex items-center gap-1.5 rounded-lg border border-zinc-800 bg-zinc-900 px-2 py-1.5 text-xs text-zinc-400 hover:border-zinc-700 hover:text-red-300"
          >
            <span className="hidden xl:inline max-w-[90px] truncate">{username}</span>
            <LogOut className="h-3.5 w-3.5" />
          </button>
        )}
      </div>

      {/* Row 2: Multi-select Type filter chips (including Folders) + Search + Sort */}
      <div className="flex flex-wrap items-center gap-2 border-t border-zinc-900 px-3 py-2 sm:px-4">
        <div className="flex items-center gap-1.5 overflow-x-auto py-0.5">
          <button
            type="button"
            onClick={onToggleAllTypes}
            title={allSelected ? 'Click to deselect all types' : 'Click to select all types'}
            className={`flex shrink-0 items-center gap-1.5 rounded-full border px-2.5 py-1 text-xs font-medium transition ${
              allSelected
                ? 'border-zinc-100 bg-zinc-100 text-zinc-950'
                : selectedTypes.length === 0
                  ? 'border-zinc-700 bg-zinc-950 text-zinc-500 hover:bg-zinc-800 hover:text-zinc-200'
                  : 'border-zinc-700 bg-zinc-800 text-zinc-200 hover:bg-zinc-700'
            }`}
          >
            <span>All</span>
            <span
              className={`text-[10px] ${
                allSelected ? 'text-zinc-600' : 'text-zinc-400'
              }`}
            >
              {counts.all ?? 0}
              {hasMore ? '+' : ''}
            </span>
          </button>

          {BUCKET_TABS.map((tab) => {
            const active = selectedTypes.includes(tab.id);
            const count = counts[tab.id] ?? 0;
            return (
              <button
                key={tab.id}
                type="button"
                onClick={() => onToggleType(tab.id)}
                title={`Toggle ${tab.label} filter (multi-select enabled)`}
                className={`flex shrink-0 items-center gap-1.5 rounded-full border px-2.5 py-1 text-xs font-medium transition ${
                  active
                    ? 'border-indigo-500/60 bg-indigo-500/25 text-indigo-100'
                    : 'border-zinc-800/80 bg-zinc-900 text-zinc-400 hover:border-zinc-700 hover:bg-zinc-800 hover:text-zinc-200'
                }`}
              >
                <span>{tab.label}</span>
                <span
                  className={`text-[10px] ${
                    active ? 'text-indigo-300' : 'text-zinc-500'
                  }`}
                >
                  {count}
                  {hasMore ? '+' : ''}
                </span>
              </button>
            );
          })}
        </div>

        <div className="ml-auto flex flex-wrap items-center gap-2">
          {/* Search */}
          <div className="relative">
            <Search className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-zinc-500" />
            <input
              type="text"
              value={search}
              onChange={(e) => onSearch(e.target.value)}
              placeholder={recursive ? 'Filter all nested items...' : 'Filter folder...'}
              className="w-40 sm:w-52 rounded-lg border border-zinc-800 bg-zinc-900 pl-8 pr-7 py-1 text-xs text-zinc-100 placeholder-zinc-500 focus:border-indigo-500 focus:outline-none"
            />
            {search && (
              <button
                type="button"
                onClick={() => onSearch('')}
                className="absolute right-2 top-1/2 -translate-y-1/2 text-zinc-500 hover:text-zinc-200"
              >
                <X className="h-3.5 w-3.5" />
              </button>
            )}
          </div>

          {/* Sort */}
          <div className="flex items-center gap-1">
            <select
              value={sortBy}
              onChange={(e) => onSortBy(e.target.value as SortBy)}
              className="rounded-lg border border-zinc-800 bg-zinc-900 px-2 py-1 text-xs text-zinc-200 focus:border-indigo-500 focus:outline-none"
            >
              <option value="name">Name (smart)</option>
              <option value="date">Modified</option>
              <option value="size">Size</option>
              <option value="type">Type</option>
              <option value="random">Shuffle</option>
            </select>

            {sortBy === 'random' ? (
              <button
                type="button"
                onClick={onReshuffle}
                title="Shuffle again"
                className="rounded-lg border border-zinc-800 bg-zinc-900 p-1.5 text-zinc-300 hover:border-zinc-700 hover:text-zinc-100"
              >
                <Shuffle className="h-3.5 w-3.5" />
              </button>
            ) : (
              <button
                type="button"
                onClick={onToggleSortOrder}
                title={sortOrder === 'asc' ? 'Ascending' : 'Descending'}
                className="rounded-lg border border-zinc-800 bg-zinc-900 p-1.5 text-zinc-300 hover:border-zinc-700 hover:text-zinc-100"
              >
                {sortOrder === 'asc' ? (
                  <ArrowDownAZ className="h-3.5 w-3.5" />
                ) : (
                  <ArrowUpAZ className="h-3.5 w-3.5" />
                )}
              </button>
            )}
          </div>
        </div>
      </div>
    </header>
  );
}
