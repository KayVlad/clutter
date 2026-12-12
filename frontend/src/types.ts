export type FileCategory =
  | 'folder'
  | 'image'
  | 'video'
  | 'audio'
  | 'pdf'
  | 'archive'
  | 'markdown'
  | 'text'
  | 'other';

export type FilterBucket = 'folder' | 'image' | 'video' | 'audio' | 'doc' | 'other';
export type FilterType = 'all' | FilterBucket;
export const ALL_FILTER_BUCKETS: FilterBucket[] = [
  'folder',
  'image',
  'video',
  'audio',
  'doc',
  'other',
];
export type SortBy = 'name' | 'date' | 'size' | 'type' | 'random';
export type SortOrder = 'asc' | 'desc';
export type ViewMode = 'grid' | 'list';

export interface DirNode {
  name: string;
  label?: string;
  path: string;
  hasChildren: boolean;
  isMount?: boolean;
  readOnly?: boolean;
  fromCache?: boolean;
  cachedChildren?: DirNode[];
}

export interface FileEntry {
  name: string;
  path: string;
  dir: string;
  isDir: boolean;
  size: number;
  modTime: number;
  category: FileCategory;
  ext: string;
  mime: string;
  rotatable: boolean;
  hasThumb: boolean;
  needsPreview: boolean;
  needsTranscode: boolean;
  isMount?: boolean;
  readOnly?: boolean;
}

export interface ListResult {
  path: string;
  recursive: boolean;
  recursiveSkipped?: boolean;
  notice?: string;
  files: FileEntry[];
  counts: Record<FilterType, number>;
  total: number;
  hasMore?: boolean;
  nextCursor?: string;
  paged?: boolean;
  scannedDirs?: number;
  currentDepth?: number;
}

export interface MountInfo {
  id: string;
  name: string;
  readOnly: boolean;
}

export interface AuthState {
  enabled: boolean;
  authenticated: boolean;
  username: string;
  role: 'admin' | 'user' | '';
  canEdit: boolean;
  allAccess?: boolean;
  allowedFolders?: string[];
  deniedFolders?: string[];
}

export interface UserRecord {
  username: string;
  role: 'admin' | 'user';
  canEdit: boolean;
  allAccess: boolean;
  allowedFolders: string[];
  deniedFolders: string[];
}

export interface AppConfig {
  deleteMode: 'trash' | 'permanent';
  showHidden: boolean;
  readOnly: boolean;
  globalReadOnly?: boolean;
  userCanEdit?: boolean;
  isAdmin?: boolean;
  authEnabled: boolean;
  hasFfmpeg: boolean;
  hasPdftoppm: boolean;
  trashRetentionDays: number;
  trashCount: number;
  multiMount?: boolean;
  mounts?: MountInfo[];
  mountLabels?: Record<string, string>;
}

export interface ArchiveEntry {
  name: string;
  size: number;
  isDir: boolean;
  modTime: number;
  category: FileCategory | '';
  ext: string;
  mime: string;
}

export interface ArchiveListResponse {
  path: string;
  entries: ArchiveEntry[];
  truncated: boolean;
}

export interface DuplicateGroup {
  hash: string;
  size: number;
  reclaimableBytes: number;
  files: FileEntry[];
}

export interface DuplicateResult {
  path: string;
  recursive: boolean;
  needsMountSelection?: boolean;
  scannedFiles: number;
  totalGroups: number;
  totalReclaimableBytes: number;
  groups: DuplicateGroup[];
}

export interface CategoryStat {
  count: number;
  bytes: number;
}

export interface FolderStat {
  name: string;
  path: string;
  count: number;
  bytes: number;
  isMount?: boolean;
  readOnly?: boolean;
  diskTotal?: number;
  diskFree?: number;
}

export interface StatsResult {
  path: string;
  needsMountSelection?: boolean;
  totalFiles: number;
  totalBytes: number;
  diskTotal?: number;
  diskFree?: number;
  byCategory: Record<string, CategoryStat>;
  folders: FolderStat[];
  largest: FileEntry[];
}

export interface BulkRenamePayload {
  paths: string[];
  mode: 'prefix' | 'suffix' | 'replace' | 'sequence';
  value: string;
  replaceWith?: string;
  startIndex?: number;
  padWidth?: number;
}

export interface TrashItem {
  id: string;
  originalPath: string;
  originalDir: string;
  name: string;
  isDir: boolean;
  size: number;
  category: FileCategory | 'folder';
  ext: string;
  hasThumb: boolean;
  deletedAt: number;
  expiresAt?: number;
}

export interface TrashListResponse {
  items: TrashItem[];
  count: number;
  totalSize: number;
  retentionDays: number;
}

export interface TrashRestoreResponse {
  restored: Array<{ id: string; isDir: boolean; restoredPath: string; entry?: FileEntry }>;
  errors: Array<{ id: string; error: string }>;
}

export interface TrashPurgeResponse {
  purged: string[];
  errors: Array<{ id: string; error: string }>;
}

export interface TextPreview {
  path: string;
  content: string;
  truncated: boolean;
  size: number;
}

export interface MoveResponse {
  moved: Array<{ from: string; entry: FileEntry }>;
  errors: Array<{ path: string; error: string }>;
}

export interface DeleteResponse {
  deleted: string[];
  trashIds?: string[];
  mode: 'trash' | 'permanent';
  errors: Array<{ path: string; error: string }>;
}

export interface FileMetadata {
  width?: number;
  height?: number;
  durationSec?: number;
  videoCodec?: string;
  audioCodec?: string;
  bitrate?: number;
  fps?: string;
  cameraMake?: string;
  cameraModel?: string;
  dateTaken?: string;
  orientation?: number;
  sha256?: string;
}

export interface FileInfoResponse {
  entry: FileEntry;
  meta: FileMetadata;
}

export interface ShareRecord {
  token: string;
  path: string;
  isDir: boolean;
  createdBy: string;
  createdAt: number;
  expiresAt?: number;
  hasPassword: boolean;
}

export interface ShortcutItem {
  path: string;
  label: string;
}
