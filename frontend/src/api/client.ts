import type {
  AppConfig,
  ArchiveListResponse,
  AuthState,
  BulkRenamePayload,
  DeleteResponse,
  DirNode,
  DuplicateResult,
  FileEntry,
  FileInfoResponse,
  FilterBucket,
  ListResult,
  MoveResponse,
  ShareRecord,
  ShortcutItem,
  SortBy,
  SortOrder,
  StatsResult,
  TextPreview,
  TrashListResponse,
  TrashPurgeResponse,
  TrashRestoreResponse,
  UserRecord,
} from '../types';

export class ApiError extends Error {
  status: number;
  constructor(message: string, status: number) {
    super(message);
    this.status = status;
  }
}

let onUnauthorized: (() => void) | null = null;

export function setUnauthorizedHandler(fn: () => void) {
  onUnauthorized = fn;
}

async function request<T>(url: string, init?: RequestInit): Promise<T> {
  const res = await fetch(url, {
    credentials: 'same-origin',
    ...init,
    headers: {
      ...(init?.body ? { 'Content-Type': 'application/json' } : {}),
      ...(init?.headers ?? {}),
    },
  });

  if (res.status === 401 && !url.startsWith('/api/auth/')) {
    onUnauthorized?.();
  }

  const data = await res.json().catch(() => ({}));
  if (!res.ok) {
    throw new ApiError(data.error || `Request failed (${res.status})`, res.status);
  }
  return data as T;
}

export function rawUrl(filePath: string, modTime?: number, download = false): string {
  const params = new URLSearchParams({ path: filePath });
  if (modTime) params.set('v', String(modTime));
  if (download) params.set('download', '1');
  return `/api/raw?${params.toString()}`;
}

export function previewUrl(filePath: string, modTime?: number): string {
  const params = new URLSearchParams({ path: filePath });
  if (modTime) params.set('v', String(modTime));
  return `/api/preview?${params.toString()}`;
}

export function archiveEntryUrl(archivePath: string, entryName: string, download = false): string {
  const params = new URLSearchParams({ path: archivePath, entry: entryName });
  if (download) params.set('download', '1');
  return `/api/archive/entry?${params.toString()}`;
}

export function thumbUrl(filePath: string, modTime?: number): string {
  const params = new URLSearchParams({ path: filePath });
  if (modTime) params.set('v', String(modTime));
  return `/api/thumb?${params.toString()}`;
}

export function trashThumbUrl(id: string): string {
  const params = new URLSearchParams({ id });
  return `/api/trash/thumb?${params.toString()}`;
}

export const api = {
  authMe: () => request<AuthState>('/api/auth/me'),

  login: (username: string, password: string) =>
    request<{ authenticated: boolean; username: string; role: 'admin' | 'user'; canEdit: boolean }>(
      '/api/auth/login',
      {
        method: 'POST',
        body: JSON.stringify({ username, password }),
      }
    ),

  logout: () =>
    request<{ ok: boolean }>('/api/auth/logout', {
      method: 'POST',
    }),

  config: () => request<AppConfig>('/api/config'),

  tree: (dirPath: string) => {
    const params = new URLSearchParams();
    if (dirPath) params.set('path', dirPath);
    return request<{ path: string; children: DirNode[] }>(`/api/tree?${params.toString()}`);
  },

  dirs: () => request<{ dirs: string[] }>('/api/dirs'),

  files: (opts: {
    path: string;
    recursive: boolean;
    types: FilterBucket[];
    sort: SortBy;
    order: SortOrder;
    q: string;
    seed: number;
    cursor?: string;
    limit?: number;
  }) => {
    const params = new URLSearchParams();
    if (opts.path) params.set('path', opts.path);
    if (opts.recursive) params.set('recursive', '1');
    if (opts.types.length === 0) {
      params.set('types', 'none');
    } else if (opts.types.length < 6) {
      params.set('types', opts.types.join(','));
    }
    params.set('sort', opts.sort);
    params.set('order', opts.order);
    if (opts.q.trim()) params.set('q', opts.q.trim());
    if (opts.sort === 'random') params.set('seed', String(opts.seed));
    if (opts.cursor) params.set('cursor', opts.cursor);
    if (opts.limit && opts.limit > 0) params.set('limit', String(opts.limit));
    return request<ListResult>(`/api/files?${params.toString()}`);
  },

  textPreview: (filePath: string, modTime?: number) => {
    const params = new URLSearchParams({ path: filePath });
    if (modTime) params.set('v', String(modTime));
    return request<TextPreview>(`/api/text?${params.toString()}`);
  },

  rename: (filePath: string, newName: string) =>
    request<{ from?: string; entry: FileEntry }>('/api/edit/rename', {
      method: 'POST',
      body: JSON.stringify({ path: filePath, newName }),
    }),

  rotate: (filePath: string, direction: 'cw' | 'ccw') =>
    request<{ entry: FileEntry }>('/api/edit/rotate', {
      method: 'POST',
      body: JSON.stringify({ path: filePath, direction }),
    }),

  move: (paths: string[], targetDir: string) =>
    request<MoveResponse>('/api/edit/move', {
      method: 'POST',
      body: JSON.stringify({ paths, targetDir }),
    }),

  delete: (paths: string[]) =>
    request<DeleteResponse>('/api/edit/delete', {
      method: 'POST',
      body: JSON.stringify({ paths }),
    }),

  createFolder: (folderPath: string) =>
    request<{ path: string }>('/api/folders', {
      method: 'POST',
      body: JSON.stringify({ path: folderPath }),
    }),

  renameFolder: (folderPath: string, newName: string) =>
    request<{ from: string; path: string; name: string }>('/api/folders/rename', {
      method: 'POST',
      body: JSON.stringify({ path: folderPath, newName }),
    }),

  moveFolder: (folderPath: string, targetDir: string) =>
    request<{ from: string; path: string }>('/api/folders/move', {
      method: 'POST',
      body: JSON.stringify({ path: folderPath, targetDir }),
    }),

  deleteFolder: (folderPath: string) =>
    request<{ deleted: string; trashId?: string; mode: 'trash' | 'permanent' }>(
      '/api/folders/delete',
      {
        method: 'POST',
        body: JSON.stringify({ path: folderPath }),
      }
    ),

  fileInfo: (filePath: string, includeHash = false) => {
    const params = new URLSearchParams({ path: filePath });
    if (includeHash) params.set('hash', '1');
    return request<FileInfoResponse>(`/api/info?${params.toString()}`);
  },

  listShares: (filePath?: string) => {
    const params = new URLSearchParams();
    if (filePath) params.set('path', filePath);
    return request<{ shares: ShareRecord[] }>(`/api/shares?${params.toString()}`);
  },

  createShare: (filePath: string, expiresInHours: number, password?: string) =>
    request<{ share: ShareRecord; url: string }>('/api/shares', {
      method: 'POST',
      body: JSON.stringify({ path: filePath, expiresInHours, password: password || '' }),
    }),

  revokeShare: (token: string) =>
    request<{ revoked: string }>(`/api/shares/${encodeURIComponent(token)}`, {
      method: 'DELETE',
    }),

  shortcuts: () => request<{ shortcuts: ShortcutItem[] }>('/api/shortcuts'),

  upsertShortcut: (folderPath: string, label?: string) =>
    request<{ shortcuts: ShortcutItem[] }>('/api/shortcuts', {
      method: 'POST',
      body: JSON.stringify({ path: folderPath, label: label || '' }),
    }),

  deleteShortcut: (folderPath: string) => {
    const params = new URLSearchParams({ path: folderPath });
    return request<{ shortcuts: ShortcutItem[] }>(`/api/shortcuts?${params.toString()}`, {
      method: 'DELETE',
    });
  },

  trashList: () => request<TrashListResponse>('/api/trash'),

  trashRestore: (ids: string[]) =>
    request<TrashRestoreResponse>('/api/trash/restore', {
      method: 'POST',
      body: JSON.stringify({ ids }),
    }),

  trashPurge: (ids: string[]) =>
    request<TrashPurgeResponse>('/api/trash/purge', {
      method: 'POST',
      body: JSON.stringify({ ids }),
    }),

  trashEmpty: () =>
    request<{ purgedCount: number }>('/api/trash/empty', {
      method: 'POST',
    }),

  archiveList: (filePath: string) => {
    const params = new URLSearchParams({ path: filePath });
    return request<ArchiveListResponse>(`/api/archive/list?${params.toString()}`);
  },

  duplicates: (dirPath: string, recursive: boolean) => {
    const params = new URLSearchParams();
    if (dirPath) params.set('path', dirPath);
    if (recursive) params.set('recursive', '1');
    return request<DuplicateResult>(`/api/duplicates?${params.toString()}`);
  },

  stats: (dirPath: string) => {
    const params = new URLSearchParams();
    if (dirPath) params.set('path', dirPath);
    return request<StatsResult>(`/api/stats?${params.toString()}`);
  },

  saveText: (filePath: string, content: string) =>
    request<{ entry: FileEntry }>('/api/edit/text', {
      method: 'POST',
      body: JSON.stringify({ path: filePath, content }),
    }),

  bulkRename: (payload: BulkRenamePayload) =>
    request<{ renamed: Array<{ from: string; entry: FileEntry }> }>('/api/edit/bulk-rename', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  uploadFiles: async (dirPath: string, fileList: File[]) => {
    const form = new FormData();
    for (const f of fileList) {
      form.append('files', f, f.name);
    }
    const params = new URLSearchParams();
    if (dirPath) params.set('path', dirPath);
    const res = await fetch(`/api/upload?${params.toString()}`, {
      method: 'POST',
      credentials: 'same-origin',
      body: form,
    });
    if (res.status === 401) {
      onUnauthorized?.();
    }
    const data = await res.json().catch(() => ({}));
    if (!res.ok) {
      throw new ApiError(data.error || `Upload failed (${res.status})`, res.status);
    }
    return data as { uploaded: FileEntry[] };
  },

  uploadFileResumable: async (
    targetDir: string,
    file: File,
    onProgress: (info: { uploadedBytes: number; totalBytes: number; resumed: boolean }) => void,
    signal?: AbortSignal
  ): Promise<FileEntry> => {
    const init = await request<{
      uploadId: string;
      offset: number;
      chunkSize: number;
      totalSize: number;
      resumed: boolean;
    }>('/api/upload/init', {
      method: 'POST',
      signal,
      body: JSON.stringify({
        targetDir,
        filename: file.name,
        totalSize: file.size,
        lastModified: file.lastModified || 0,
      }),
    });

    let offset = init.offset;
    const chunkSize = init.chunkSize || 4 * 1024 * 1024;
    const resumed = init.resumed;
    onProgress({ uploadedBytes: offset, totalBytes: file.size, resumed });

    while (offset < file.size) {
      if (signal?.aborted) {
        void request(`/api/upload/${encodeURIComponent(init.uploadId)}`, { method: 'DELETE' }).catch(() => {});
        throw new DOMException('Upload cancelled', 'AbortError');
      }

      const end = Math.min(offset + chunkSize, file.size);
      const blob = file.slice(offset, end);

      let attempt = 0;
      while (true) {
        attempt++;
        try {
          const res = await fetch(`/api/upload/${encodeURIComponent(init.uploadId)}`, {
            method: 'PATCH',
            credentials: 'same-origin',
            signal,
            headers: {
              'Content-Type': 'application/octet-stream',
              'Upload-Offset': String(offset),
            },
            body: blob,
          });
          if (res.status === 401) {
            onUnauthorized?.();
          }
          const data = await res.json().catch(() => ({}));
          if (res.status === 409 && typeof data.offset === 'number') {
            // Resync offset from server
            offset = data.offset;
            onProgress({ uploadedBytes: offset, totalBytes: file.size, resumed: true });
            break;
          }
          if (!res.ok) {
            throw new ApiError(data.error || `Chunk upload failed (${res.status})`, res.status);
          }
          offset = data.offset;
          onProgress({ uploadedBytes: offset, totalBytes: file.size, resumed });
          break;
        } catch (err) {
          if (err instanceof DOMException && err.name === 'AbortError') {
            void request(`/api/upload/${encodeURIComponent(init.uploadId)}`, { method: 'DELETE' }).catch(() => {});
            throw err;
          }
          if (attempt >= 3 || (err instanceof ApiError && err.status >= 400 && err.status < 500 && err.status !== 409)) {
            throw err;
          }
          await new Promise((r) => setTimeout(r, 600 * attempt));
        }
      }
    }

    const done = await request<{ entry: FileEntry }>(
      `/api/upload/${encodeURIComponent(init.uploadId)}/complete`,
      { method: 'POST', signal }
    );
    return done.entry;
  },

  adminUsers: () => request<{ users: UserRecord[]; enabled: boolean }>('/api/admin/users'),

  adminAllDirs: () => request<{ dirs: string[] }>('/api/admin/dirs'),

  adminTree: (dirPath: string) => {
    const params = new URLSearchParams();
    if (dirPath) params.set('path', dirPath);
    return request<{ path: string; children: DirNode[] }>(`/api/admin/tree?${params.toString()}`);
  },

  adminRenameMount: (id: string, label: string) =>
    request<{ id: string; label: string; mountLabels: Record<string, string> }>(
      `/api/admin/mounts/${encodeURIComponent(id)}/rename`,
      {
        method: 'POST',
        body: JSON.stringify({ label }),
      }
    ),

  adminCreateUser: (payload: {
    username: string;
    password: string;
    role: 'admin' | 'user';
    canEdit: boolean;
    allAccess: boolean;
    allowedFolders: string[];
    deniedFolders: string[];
  }) =>
    request<{ user: UserRecord }>('/api/admin/users', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  adminUpdateUser: (
    username: string,
    payload: {
      password?: string;
      role?: 'admin' | 'user';
      canEdit?: boolean;
      allAccess?: boolean;
      allowedFolders?: string[];
      deniedFolders?: string[];
    }
  ) =>
    request<{ user: UserRecord }>(`/api/admin/users/${encodeURIComponent(username)}`, {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),

  adminDeleteUser: (username: string) =>
    request<{ deleted: string }>(`/api/admin/users/${encodeURIComponent(username)}`, {
      method: 'DELETE',
    }),
};
