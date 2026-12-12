import { useCallback, useEffect, useMemo, useState } from 'react';
import {
  Check,
  ChevronDown,
  ChevronRight,
  EyeOff,
  Folder,
  HardDrive,
  Lock,
  Menu,
  Pencil,
  Plus,
  RefreshCw,
  Save,
  Search,
  Shield,
  Trash2,
  User as UserIcon,
  X,
} from 'lucide-react';
import { api, ApiError } from '../api/client';
import type { DirNode, UserRecord } from '../types';

interface AdminUsersViewProps {
  currentUsername: string;
  multiMount?: boolean;
  onOpenMobileMenu: () => void;
  onSelfPermissionsChanged: () => void;
  onMountLabelRenamed: () => void;
  onNotify: (msg: string, isError?: boolean) => void;
}

function evalFolderAccess(
  dirPath: string,
  allAccess: boolean,
  allowed: Set<string>,
  denied: Set<string>
): { access: boolean; source: 'explicit-allow' | 'explicit-deny' | 'inherited-allow' | 'inherited-deny' | 'default' } {
  let cur = dirPath;
  let depth = 0;
  while (true) {
    if (denied.has(cur)) {
      return { access: false, source: depth === 0 ? 'explicit-deny' : 'inherited-deny' };
    }
    if (allowed.has(cur)) {
      return { access: true, source: depth === 0 ? 'explicit-allow' : 'inherited-allow' };
    }
    if (cur === '') break;
    const slash = cur.lastIndexOf('/');
    cur = slash >= 0 ? cur.slice(0, slash) : '';
    depth++;
  }
  return { access: allAccess, source: 'default' };
}

export function AdminUsersView({
  currentUsername,
  multiMount,
  onOpenMobileMenu,
  onSelfPermissionsChanged,
  onMountLabelRenamed,
  onNotify,
}: AdminUsersViewProps) {
  const [users, setUsers] = useState<UserRecord[]>([]);
  const [childrenMap, setChildrenMap] = useState<Record<string, DirNode[]>>({});
  const [expanded, setExpanded] = useState<Record<string, boolean>>({});
  const [loadingNodes, setLoadingNodes] = useState<Record<string, boolean>>({});
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);

  // Selected user for editing, or '__new__' when creating
  const [selectedUser, setSelectedUser] = useState<string | '__new__' | null>(null);

  // Form state
  const [username, setUsername] = useState('');
  const [password, setPassword] = useState('');
  const [role, setRole] = useState<'admin' | 'user'>('user');
  const [canEdit, setCanEdit] = useState(true);
  const [allAccess, setAllAccess] = useState(false);
  const [allowedFolders, setAllowedFolders] = useState<string[]>([]);
  const [deniedFolders, setDeniedFolders] = useState<string[]>([]);
  const [dirSearch, setDirSearch] = useState('');

  const loadTreeNode = useCallback(
    async (dirPath: string) => {
      setLoadingNodes((prev) => ({ ...prev, [dirPath]: true }));
      try {
        const res = await api.adminTree(dirPath);
        setChildrenMap((prev) => ({ ...prev, [dirPath]: res.children }));
      } catch (err) {
        onNotify(err instanceof ApiError ? err.message : 'Failed to load folder tree', true);
      } finally {
        setLoadingNodes((prev) => ({ ...prev, [dirPath]: false }));
      }
    },
    [onNotify]
  );

  // Spindown-safe: loads ONLY users + top-level root/mounts (0 disk I/O on sleeping mounts!)
  const loadAll = useCallback(async () => {
    setLoading(true);
    try {
      const [uRes, tRes] = await Promise.all([api.adminUsers(), api.adminTree('')]);
      setUsers(uRes.users);
      setChildrenMap((prev) => ({ ...prev, '': tRes.children }));
      setSelectedUser((prev) => {
        if (prev === '__new__') return prev;
        if (prev && uRes.users.some((u) => u.username === prev)) return prev;
        return uRes.users[0]?.username ?? '__new__';
      });
    } catch (err) {
      onNotify(err instanceof ApiError ? err.message : 'Failed to load admin data', true);
    } finally {
      setLoading(false);
    }
  }, [onNotify]);

  useEffect(() => {
    void loadAll();
  }, [loadAll]);

  // Populate editor form whenever selectedUser changes
  useEffect(() => {
    if (selectedUser === '__new__') {
      setUsername('');
      setPassword('');
      setRole('user');
      setCanEdit(false);
      setAllAccess(false);
      setAllowedFolders([]);
      setDeniedFolders([]);
      return;
    }
    const found = users.find((u) => u.username === selectedUser);
    if (!found) return;
    setUsername(found.username);
    setPassword('');
    setRole(found.role);
    setCanEdit(found.canEdit);
    setAllAccess(found.allAccess);
    setAllowedFolders(found.allowedFolders ?? []);
    setDeniedFolders(found.deniedFolders ?? []);
  }, [selectedUser, users]);

  const allowedSet = useMemo(() => new Set(allowedFolders), [allowedFolders]);
  const deniedSet = useMemo(() => new Set(deniedFolders), [deniedFolders]);

  function toggleExpand(dirPath: string) {
    const willOpen = !expanded[dirPath];
    setExpanded((prev) => ({ ...prev, [dirPath]: willOpen }));
    if (willOpen && !childrenMap[dirPath]) {
      void loadTreeNode(dirPath);
    }
  }

  function toggleFolderPermission(dirPath: string) {
    const current = evalFolderAccess(dirPath, allAccess, allowedSet, deniedSet);
    const nextAllowed = new Set(allowedFolders);
    const nextDenied = new Set(deniedFolders);

    // Clear any stale overrides on descendants when toggling a parent folder so inheritance stays clean
    const prefix = dirPath + '/';
    for (const p of Array.from(nextAllowed)) {
      if (p.startsWith(prefix)) nextAllowed.delete(p);
    }
    for (const p of Array.from(nextDenied)) {
      if (p.startsWith(prefix)) nextDenied.delete(p);
    }

    if (current.access) {
      nextAllowed.delete(dirPath);
      const afterRemove = evalFolderAccess(dirPath, allAccess, nextAllowed, nextDenied);
      if (afterRemove.access) {
        nextDenied.add(dirPath);
      }
    } else {
      nextDenied.delete(dirPath);
      const afterRemove = evalFolderAccess(dirPath, allAccess, nextAllowed, nextDenied);
      if (!afterRemove.access) {
        nextAllowed.add(dirPath);
      }
    }

    setAllowedFolders(Array.from(nextAllowed).sort());
    setDeniedFolders(Array.from(nextDenied).sort());
  }

  async function handleRenameMountLabel(mountId: string, currentLabel: string) {
    const next = window.prompt(
      `Rename display label for mount "/${mountId}" (does not touch disk or permissions):`,
      currentLabel
    );
    if (!next || next.trim() === '' || next.trim() === currentLabel) return;
    try {
      const res = await api.adminRenameMount(mountId, next.trim());
      onNotify(`Mount "${mountId}" renamed to "${res.label}"`);
      await loadTreeNode('');
      onMountLabelRenamed();
    } catch (err) {
      onNotify(err instanceof ApiError ? err.message : 'Rename mount label failed', true);
    }
  }

  async function handleSave() {
    setSaving(true);
    try {
      if (selectedUser === '__new__') {
        const res = await api.adminCreateUser({
          username: username.trim(),
          password,
          role,
          canEdit,
          allAccess,
          allowedFolders,
          deniedFolders,
        });
        onNotify(`Created user "${res.user.username}"`);
        setSelectedUser(res.user.username);
        await loadAll();
      } else if (selectedUser) {
        await api.adminUpdateUser(selectedUser, {
          ...(password ? { password } : {}),
          role,
          canEdit,
          allAccess,
          allowedFolders,
          deniedFolders,
        });
        onNotify(`Saved permissions for "${selectedUser}"`);
        setPassword('');
        await loadAll();
        if (selectedUser.toLowerCase() === currentUsername.toLowerCase()) {
          onSelfPermissionsChanged();
        }
      }
    } catch (err) {
      onNotify(err instanceof ApiError ? err.message : 'Failed to save user', true);
    } finally {
      setSaving(false);
    }
  }

  async function handleDeleteUser(target: string) {
    if (!window.confirm(`Delete user "${target}"?`)) return;
    setSaving(true);
    try {
      await api.adminDeleteUser(target);
      onNotify(`Deleted user "${target}"`);
      setSelectedUser(null);
      await loadAll();
    } catch (err) {
      onNotify(err instanceof ApiError ? err.message : 'Delete user failed', true);
    } finally {
      setSaving(false);
    }
  }

  const q = dirSearch.trim().toLowerCase();

  function renderTreeRows(parentPath: string, depth: number) {
    const nodes = childrenMap[parentPath];
    if (!nodes || nodes.length === 0) return null;

    return nodes.map((node) => {
      const displayName = node.label || node.name;
      const isOpen = !!expanded[node.path];
      const isLoadingNode = !!loadingNodes[node.path];
      const eff = evalFolderAccess(node.path, allAccess, allowedSet, deniedSet);

      const matchesSelf =
        !q ||
        displayName.toLowerCase().includes(q) ||
        node.path.toLowerCase().includes(q);
      const renderedChildren =
        isOpen && node.hasChildren ? renderTreeRows(node.path, depth + 1) : null;
      const hasMatchingChildren = Array.isArray(renderedChildren)
        ? renderedChildren.some(Boolean)
        : !!renderedChildren;

      if (q && !matchesSelf && !hasMatchingChildren) return null;

      return (
        <div key={node.path}>
          <div
            style={{ paddingLeft: `${depth * 18 + 8}px` }}
            className="flex w-full items-center justify-between gap-2 pr-3 py-1.5 text-left text-xs hover:bg-zinc-800/50 transition"
          >
            <div className="flex min-w-0 flex-1 items-center gap-1.5">
              <button
                type="button"
                aria-label={isOpen ? 'Collapse folder' : 'Expand folder'}
                title={
                  node.hasChildren
                    ? isOpen
                      ? 'Collapse'
                      : 'Expand subfolders (reads disk on demand)'
                    : undefined
                }
                onClick={() => node.hasChildren && toggleExpand(node.path)}
                className={`flex h-5 w-5 shrink-0 items-center justify-center rounded hover:bg-zinc-700/60 ${
                  node.hasChildren ? 'text-zinc-400' : 'opacity-0 pointer-events-none'
                }`}
              >
                {isLoadingNode ? (
                  <RefreshCw className="h-3 w-3 animate-spin text-zinc-500" />
                ) : isOpen ? (
                  <ChevronDown className="h-3.5 w-3.5" />
                ) : (
                  <ChevronRight className="h-3.5 w-3.5" />
                )}
              </button>

              <button
                type="button"
                onClick={() => toggleFolderPermission(node.path)}
                className="flex min-w-0 flex-1 items-center gap-2 text-left"
              >
                <span
                  className={`flex h-4.5 w-4.5 shrink-0 items-center justify-center rounded border transition ${
                    eff.access
                      ? 'border-emerald-400 bg-emerald-600 text-white'
                      : 'border-zinc-700 bg-zinc-900 text-transparent'
                  }`}
                >
                  <Check className="h-3 w-3" />
                </span>
                {node.isMount ? (
                  <HardDrive
                    className={`h-3.5 w-3.5 shrink-0 ${
                      eff.access ? 'text-sky-400' : 'text-zinc-600'
                    }`}
                  />
                ) : (
                  <Folder
                    className={`h-3.5 w-3.5 shrink-0 ${
                      eff.access ? 'text-amber-400/90' : 'text-zinc-600'
                    }`}
                  />
                )}
                <span
                  title={`${displayName} (/${node.path})`}
                  className={`truncate ${node.isMount ? 'font-medium' : 'font-mono'} ${
                    eff.access ? 'text-zinc-100' : 'text-zinc-500 line-through'
                  }`}
                >
                  {displayName}
                </span>
                {node.isMount && node.label && node.label !== node.name && (
                  <span className="hidden sm:inline shrink-0 font-mono text-[10px] text-zinc-500">
                    /{node.name}
                  </span>
                )}
                {node.readOnly && (
                  <span title="Mounted read-only (:ro)" className="shrink-0 text-amber-400/75">
                    <Lock className="h-3 w-3" />
                  </span>
                )}
              </button>
            </div>

            <div className="flex shrink-0 items-center gap-1.5">
              {node.isMount && (
                <button
                  type="button"
                  title="Rename mount display label"
                  onClick={() => void handleRenameMountLabel(node.path, displayName)}
                  className="rounded p-1 text-zinc-500 hover:bg-zinc-800 hover:text-sky-300"
                >
                  <Pencil className="h-3 w-3" />
                </button>
              )}
              <button
                type="button"
                onClick={() => toggleFolderPermission(node.path)}
                className={`rounded-full px-2 py-0.5 text-[10px] font-medium ${
                  eff.source === 'explicit-allow'
                    ? 'bg-emerald-500/20 text-emerald-300'
                    : eff.source === 'inherited-allow' || (eff.source === 'default' && eff.access)
                      ? 'bg-emerald-500/10 text-emerald-400/80'
                      : eff.source === 'explicit-deny'
                        ? 'bg-red-500/20 text-red-300'
                        : 'bg-zinc-800 text-zinc-500'
                }`}
              >
                {eff.source === 'explicit-allow'
                  ? 'Allowed'
                  : eff.source === 'inherited-allow'
                    ? 'Inherited'
                    : eff.source === 'default' && eff.access
                      ? 'All access'
                      : eff.source === 'explicit-deny'
                        ? 'Hidden'
                        : eff.source === 'inherited-deny'
                          ? 'Hidden (parent)'
                          : 'No access'}
              </button>
            </div>
          </div>
          {renderedChildren}
        </div>
      );
    });
  }

  const rootNodes = childrenMap[''] ?? [];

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
            <div className="flex h-8 w-8 items-center justify-center rounded-lg bg-emerald-500/15 text-emerald-400 ring-1 ring-emerald-500/25">
              <Shield className="h-4 w-4" />
            </div>
            <div>
              <h1 className="text-sm font-semibold text-zinc-100">Users, Mounts &amp; Permissions</h1>
              <p className="text-[11px] text-zinc-400">
                Manage accounts, rename mount labels, and configure lazy-loaded folder permissions
              </p>
            </div>
          </div>

          <div className="ml-auto flex items-center gap-2">
            <button
              type="button"
              onClick={() => setSelectedUser('__new__')}
              className="flex items-center gap-1.5 rounded-lg bg-indigo-600 px-3 py-1.5 text-xs font-medium text-white hover:bg-indigo-500"
            >
              <Plus className="h-3.5 w-3.5" />
              New User
            </button>
            <button
              type="button"
              disabled={loading}
              onClick={() => void loadAll()}
              className="rounded-lg border border-zinc-800 bg-zinc-900 p-1.5 text-zinc-300 hover:bg-zinc-800 hover:text-white disabled:opacity-50"
            >
              <RefreshCw className={`h-4 w-4 ${loading ? 'animate-spin' : ''}`} />
            </button>
          </div>
        </div>
      </header>

      <div className="flex flex-1 flex-col md:flex-row overflow-hidden">
        {/* User list */}
        <div className="w-full md:w-64 shrink-0 border-b md:border-b-0 md:border-r border-zinc-800/80 overflow-y-auto p-3 space-y-1">
          {users.map((u) => {
            const active = selectedUser === u.username;
            const isSelf = u.username.toLowerCase() === currentUsername.toLowerCase();
            return (
              <button
                key={u.username}
                type="button"
                onClick={() => setSelectedUser(u.username)}
                className={`flex w-full items-center gap-2.5 rounded-xl px-3 py-2.5 text-left transition ${
                  active
                    ? 'bg-indigo-500/20 text-zinc-100 ring-1 ring-indigo-500/40'
                    : 'text-zinc-300 hover:bg-zinc-800/60'
                }`}
              >
                {u.role === 'admin' ? (
                  <Shield className="h-4 w-4 shrink-0 text-emerald-400" />
                ) : (
                  <UserIcon className="h-4 w-4 shrink-0 text-zinc-400" />
                )}
                <div className="min-w-0 flex-1">
                  <div className="flex items-center gap-1.5">
                    <span title={u.username} className="truncate text-xs font-semibold">
                      {u.username}
                    </span>
                    {isSelf && (
                      <span className="rounded bg-zinc-800 px-1 py-0.5 text-[9px] text-zinc-400">
                        you
                      </span>
                    )}
                  </div>
                  <p className="truncate text-[10px] text-zinc-500">
                    {u.role} · {u.canEdit ? 'can edit' : 'view-only'} ·{' '}
                    {u.allAccess
                      ? u.deniedFolders.length > 0
                        ? `all (${u.deniedFolders.length} hidden)`
                        : 'all mounts'
                      : `${u.allowedFolders.length} rule${u.allowedFolders.length === 1 ? '' : 's'}`}
                  </p>
                </div>
              </button>
            );
          })}

          {users.length === 0 && !loading && (
            <p className="p-3 text-xs text-zinc-500">
              No users configured yet. Click <strong>New User</strong> to create an admin account and enable multi-user login.
            </p>
          )}
        </div>

        {/* User Editor + Lazy Folder Permission Tree */}
        <div className="flex-1 overflow-y-auto p-4 sm:p-6">
          {selectedUser ? (
            <div className="mx-auto max-w-2xl space-y-5">
              <div className="flex items-center justify-between">
                <h2 className="text-base font-semibold text-zinc-100">
                  {selectedUser === '__new__' ? 'Create User Account' : `Edit User: ${selectedUser}`}
                </h2>
                {selectedUser !== '__new__' &&
                  selectedUser.toLowerCase() !== currentUsername.toLowerCase() && (
                    <button
                      type="button"
                      disabled={saving}
                      onClick={() => void handleDeleteUser(selectedUser)}
                      className="flex items-center gap-1.5 rounded-lg border border-red-500/30 bg-red-500/10 px-2.5 py-1.5 text-xs text-red-300 hover:bg-red-500/20 disabled:opacity-40"
                    >
                      <Trash2 className="h-3.5 w-3.5" />
                      Delete user
                    </button>
                  )}
              </div>

              {/* Account Credentials & Role */}
              <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 rounded-xl border border-zinc-800 bg-zinc-900/50 p-4">
                <div>
                  <label className="mb-1 block text-xs text-zinc-400">Username</label>
                  <input
                    type="text"
                    value={username}
                    disabled={selectedUser !== '__new__'}
                    onChange={(e) => setUsername(e.target.value)}
                    placeholder="e.g. alice"
                    className="w-full rounded-lg border border-zinc-700 bg-zinc-950 px-3 py-1.5 text-xs text-zinc-100 disabled:opacity-50 focus:border-indigo-500 focus:outline-none"
                  />
                </div>
                <div>
                  <label className="mb-1 block text-xs text-zinc-400">
                    {selectedUser === '__new__' ? 'Password (min 4 chars)' : 'New Password (leave blank to keep)'}
                  </label>
                  <input
                    type="password"
                    value={password}
                    onChange={(e) => setPassword(e.target.value)}
                    placeholder={selectedUser === '__new__' ? '••••••••' : 'Unchanged'}
                    className="w-full rounded-lg border border-zinc-700 bg-zinc-950 px-3 py-1.5 text-xs text-zinc-100 focus:border-indigo-500 focus:outline-none"
                  />
                </div>
                <div>
                  <label className="mb-1 block text-xs text-zinc-400">Role</label>
                  <select
                    value={role}
                    onChange={(e) => setRole(e.target.value as 'admin' | 'user')}
                    className="w-full rounded-lg border border-zinc-700 bg-zinc-950 px-3 py-1.5 text-xs text-zinc-100 focus:border-indigo-500 focus:outline-none"
                  >
                    <option value="user">User</option>
                    <option value="admin">Admin (can manage users &amp; permissions)</option>
                  </select>
                </div>
                <div className="flex items-end pb-1">
                  <label className="flex items-center gap-2 text-xs text-zinc-200 cursor-pointer select-none">
                    <input
                      type="checkbox"
                      checked={canEdit}
                      onChange={(e) => setCanEdit(e.target.checked)}
                      className="rounded border-zinc-700 bg-zinc-950 text-indigo-500"
                    />
                    Allow editing (rename, rotate, move, upload, trash)
                  </label>
                </div>
              </div>

              {/* Folder & Mount Permissions */}
              <div className="rounded-xl border border-zinc-800 bg-zinc-900/50 p-4 space-y-3">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div>
                    <h3 className="text-xs font-semibold uppercase tracking-wider text-zinc-300">
                      {multiMount ? 'Mount & Folder Permissions' : 'Folder Permissions'}
                    </h3>
                    <p className="mt-0.5 text-[11px] text-zinc-500">
                      Permission on a mount or folder applies to itself and its children. Click{' '}
                      <span className="font-mono text-zinc-400">&gt;</span> to expand subfolders on demand without waking other drives.
                    </p>
                  </div>
                </div>

                {/* Root / All Access Switch */}
                <div className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-zinc-800 bg-zinc-950/70 px-3 py-2.5">
                  <label className="flex items-center gap-2.5 text-xs font-medium text-zinc-100 cursor-pointer select-none">
                    <input
                      type="checkbox"
                      checked={allAccess}
                      onChange={(e) => {
                        setAllAccess(e.target.checked);
                        setAllowedFolders([]);
                        setDeniedFolders([]);
                      }}
                      className="rounded border-zinc-700 bg-zinc-900 text-indigo-500"
                    />
                    <HardDrive className="h-4 w-4 text-indigo-400" />
                    <span>
                      {multiMount
                        ? 'Access to all mounts & folders by default'
                        : 'Access to Mounted Volume (/) & all folders by default'}
                    </span>
                  </label>
                  {(allowedFolders.length > 0 || deniedFolders.length > 0) && (
                    <button
                      type="button"
                      onClick={() => {
                        setAllowedFolders([]);
                        setDeniedFolders([]);
                      }}
                      className="text-[11px] text-zinc-400 hover:text-zinc-200 underline"
                    >
                      Clear overrides
                    </button>
                  )}
                </div>

                {/* Active nested rules summary (visible even when mounts stay collapsed/spun-down) */}
                {(allowedFolders.length > 0 || deniedFolders.length > 0) && (
                  <div className="flex flex-wrap gap-1.5">
                    {allowedFolders.map((p) => (
                      <span
                        key={`allow:${p}`}
                        className="inline-flex items-center gap-1 rounded-full border border-emerald-500/30 bg-emerald-500/15 px-2 py-0.5 text-[10px] font-mono text-emerald-200"
                      >
                        +/{p}
                        <button
                          type="button"
                          onClick={() => setAllowedFolders((prev) => prev.filter((x) => x !== p))}
                          className="hover:text-white"
                        >
                          <X className="h-2.5 w-2.5" />
                        </button>
                      </span>
                    ))}
                    {deniedFolders.map((p) => (
                      <span
                        key={`deny:${p}`}
                        className="inline-flex items-center gap-1 rounded-full border border-red-500/30 bg-red-500/15 px-2 py-0.5 text-[10px] font-mono text-red-200"
                      >
                        -/{p}
                        <button
                          type="button"
                          onClick={() => setDeniedFolders((prev) => prev.filter((x) => x !== p))}
                          className="hover:text-white"
                        >
                          <X className="h-2.5 w-2.5" />
                        </button>
                      </span>
                    ))}
                  </div>
                )}

                {/* Folder Search */}
                <div className="relative">
                  <Search className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-zinc-500" />
                  <input
                    type="text"
                    value={dirSearch}
                    onChange={(e) => setDirSearch(e.target.value)}
                    placeholder="Filter loaded mounts & folders..."
                    className="w-full rounded-lg border border-zinc-800 bg-zinc-950 pl-8 pr-3 py-1.5 text-xs text-zinc-100 placeholder-zinc-500 focus:border-indigo-500 focus:outline-none"
                  />
                </div>

                {/* Lazy Folder Tree Checklist */}
                <div className="max-h-72 overflow-y-auto rounded-lg border border-zinc-800/80 bg-zinc-950/60 divide-y divide-zinc-800/40">
                  {renderTreeRows('', 0)}

                  {rootNodes.length === 0 && !loading && (
                    <div className="flex items-center justify-center gap-2 p-6 text-xs text-zinc-500">
                      <EyeOff className="h-4 w-4" />
                      No mounts or subfolders found.
                    </div>
                  )}
                </div>
              </div>

              <div className="flex justify-end">
                <button
                  type="button"
                  disabled={saving}
                  onClick={() => void handleSave()}
                  className="flex items-center gap-2 rounded-xl bg-indigo-600 px-5 py-2 text-xs font-semibold text-white hover:bg-indigo-500 disabled:opacity-50"
                >
                  <Save className="h-4 w-4" />
                  {saving
                    ? 'Saving...'
                    : selectedUser === '__new__'
                      ? 'Create User'
                      : 'Save Changes'}
                </button>
              </div>
            </div>
          ) : (
            <p className="text-xs text-zinc-500">Select a user or create a new one.</p>
          )}
        </div>
      </div>
    </div>
  );
}
