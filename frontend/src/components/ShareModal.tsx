import { useEffect, useState } from 'react';
import { Copy, ExternalLink, Folder, Link2, Lock, Trash2, X } from 'lucide-react';
import { api, ApiError } from '../api/client';
import type { ShareRecord } from '../types';
import { formatDateTime } from '../utils/format';

interface ShareModalProps {
  targetPath: string;
  isDir: boolean;
  onClose: () => void;
  onNotify: (msg: string, isError?: boolean) => void;
}

export function ShareModal({ targetPath, isDir, onClose, onNotify }: ShareModalProps) {
  const [expiryHours, setExpiryHours] = useState(24);
  const [password, setPassword] = useState('');
  const [shares, setShares] = useState<ShareRecord[]>([]);
  const [loading, setLoading] = useState(true);
  const [creating, setCreating] = useState(false);

  useEffect(() => {
    let cancelled = false;
    setLoading(true);
    api
      .listShares(targetPath === '' ? '/' : targetPath)
      .then((res) => {
        if (!cancelled) setShares(res.shares);
      })
      .catch(() => {})
      .finally(() => {
        if (!cancelled) setLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [targetPath]);

  async function handleCreate() {
    setCreating(true);
    try {
      const res = await api.createShare(targetPath, expiryHours, password.trim());
      const fullUrl = `${window.location.origin}${res.url}`;
      setShares((prev) => [res.share, ...prev]);
      setPassword('');
      void navigator.clipboard?.writeText(fullUrl).catch(() => {});
      onNotify(
        isDir
          ? 'Folder share link created & copied to clipboard'
          : 'Share link created & copied to clipboard'
      );
    } catch (err) {
      onNotify(err instanceof ApiError ? err.message : 'Failed to create share link', true);
    } finally {
      setCreating(false);
    }
  }

  async function handleRevoke(token: string) {
    try {
      await api.revokeShare(token);
      setShares((prev) => prev.filter((s) => s.token !== token));
      onNotify('Share link revoked');
    } catch (err) {
      onNotify(err instanceof ApiError ? err.message : 'Failed to revoke link', true);
    }
  }

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-black/70 p-4 backdrop-blur-xs"
      onClick={onClose}
    >
      <div
        className="w-full max-w-md rounded-2xl border border-zinc-800 bg-zinc-900 shadow-2xl text-xs"
        onClick={(e) => e.stopPropagation()}
      >
        <div className="flex items-center justify-between border-b border-zinc-800 px-4 py-3">
          <div className="flex items-center gap-2 min-w-0">
            {isDir ? (
              <Folder className="h-4 w-4 shrink-0 text-amber-400" />
            ) : (
              <Link2 className="h-4 w-4 shrink-0 text-indigo-400" />
            )}
            <div className="min-w-0">
              <h2 className="text-sm font-semibold text-zinc-100">
                {isDir ? 'Share Folder (Read-only + ZIP)' : 'Share File (Read-only)'}
              </h2>
              <p title={`/${targetPath}`} className="truncate font-mono text-[11px] text-zinc-400">
                /{targetPath}
              </p>
            </div>
          </div>
          <button
            type="button"
            onClick={onClose}
            className="rounded-lg p-1 text-zinc-400 hover:bg-zinc-800 hover:text-zinc-100"
          >
            <X className="h-4 w-4" />
          </button>
        </div>

        <div className="p-4 space-y-3 border-b border-zinc-800">
          <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
            <div>
              <label className="mb-1 block text-[11px] text-zinc-400">Expiration</label>
              <select
                value={expiryHours}
                onChange={(e) => setExpiryHours(Number(e.target.value))}
                className="w-full rounded-lg border border-zinc-700 bg-zinc-950 px-2.5 py-1.5 text-xs text-zinc-200 focus:border-indigo-500 focus:outline-none"
              >
                <option value={24}>24 hours</option>
                <option value={168}>7 days</option>
                <option value={720}>30 days</option>
                <option value={0}>Never expires</option>
              </select>
            </div>
            <div>
              <label className="mb-1 block text-[11px] text-zinc-400">
                Password (optional)
              </label>
              <input
                type="password"
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                placeholder="Open link if blank"
                className="w-full rounded-lg border border-zinc-700 bg-zinc-950 px-2.5 py-1.5 text-xs text-zinc-100 placeholder-zinc-500 focus:border-indigo-500 focus:outline-none"
              />
            </div>
          </div>

          <button
            type="button"
            disabled={creating}
            onClick={() => void handleCreate()}
            className="flex w-full items-center justify-center gap-1.5 rounded-lg bg-indigo-600 px-3 py-2 text-xs font-medium text-white hover:bg-indigo-500 disabled:opacity-50"
          >
            <Link2 className="h-3.5 w-3.5" />
            {creating ? 'Creating link...' : 'Create & Copy Share Link'}
          </button>
        </div>

        <div className="p-4 max-h-64 overflow-y-auto space-y-2">
          <p className="text-[10px] font-semibold uppercase tracking-wider text-zinc-500">
            Active links ({shares.length})
          </p>
          {loading ? (
            <p className="text-zinc-500 py-3 text-center">Loading links...</p>
          ) : shares.length === 0 ? (
            <p className="text-zinc-500 py-3 text-center">
              No active share links for this {isDir ? 'folder' : 'file'} yet.
            </p>
          ) : (
            shares.map((s) => {
              const fullUrl = `${window.location.origin}/s/${s.token}`;
              return (
                <div
                  key={s.token}
                  className="flex items-center justify-between gap-2 rounded-lg border border-zinc-800 bg-zinc-950/70 px-3 py-2"
                >
                  <div className="min-w-0 flex-1">
                    <div className="flex items-center gap-1.5">
                      <span title={fullUrl} className="truncate font-mono text-[11px] text-indigo-300">
                        /s/{s.token.slice(0, 14)}…
                      </span>
                      {s.hasPassword && (
                        <span
                          title="Password protected"
                          className="inline-flex items-center gap-0.5 rounded bg-amber-500/15 px-1.5 py-0.5 text-[10px] text-amber-300"
                        >
                          <Lock className="h-2.5 w-2.5" />
                          PW
                        </span>
                      )}
                    </div>
                    <p className="text-[10px] text-zinc-500">
                      {s.expiresAt ? `Expires ${formatDateTime(s.expiresAt)}` : 'No expiry'}
                    </p>
                  </div>
                  <button
                    type="button"
                    title="Copy full link"
                    onClick={() => {
                      void navigator.clipboard.writeText(fullUrl);
                      onNotify('Link copied');
                    }}
                    className="rounded p-1.5 text-zinc-400 hover:bg-zinc-800 hover:text-zinc-100"
                  >
                    <Copy className="h-3.5 w-3.5" />
                  </button>
                  <a
                    href={fullUrl}
                    target="_blank"
                    rel="noreferrer"
                    title="Open share page"
                    className="rounded p-1.5 text-zinc-400 hover:bg-zinc-800 hover:text-zinc-100"
                  >
                    <ExternalLink className="h-3.5 w-3.5" />
                  </a>
                  <button
                    type="button"
                    title="Revoke link"
                    onClick={() => void handleRevoke(s.token)}
                    className="rounded p-1.5 text-zinc-400 hover:bg-red-500/20 hover:text-red-300"
                  >
                    <Trash2 className="h-3.5 w-3.5" />
                  </button>
                </div>
              );
            })
          )}
        </div>
      </div>
    </div>
  );
}
