"use client";

import { useCallback, useEffect, useState } from "react";
import { useMe } from "@/hooks/use-me";
import { useToast } from "@/contexts/toast-context";
import { apiFetch, ApiError } from "@/lib/api";
import type { AdminUser, AdminUsersResponse } from "@/types/api";

const PAGE_SIZE = 20;

export default function AdminPage() {
  const { me, isLoading: meLoading } = useMe();
  const { notify } = useToast();
  const [query, setQuery] = useState("");
  const [search, setSearch] = useState("");
  const [page, setPage] = useState(1);
  const [data, setData] = useState<AdminUsersResponse | null>(null);
  const [drafts, setDrafts] = useState<Record<number, string>>({});
  const [error, setError] = useState<string | null>(null);

  const load = useCallback(async () => {
    setError(null);
    try {
      const params = new URLSearchParams({ page: String(page), page_size: String(PAGE_SIZE) });
      if (search) {
        params.set("q", search);
      }
      setData(await apiFetch<AdminUsersResponse>(`/admin/users?${params.toString()}`));
    } catch (caught) {
      setError(caught instanceof ApiError ? caught.message : "Failed to load users.");
    }
  }, [page, search]);

  useEffect(() => {
    if (me?.is_admin) {
      void load();
    }
  }, [load, me?.is_admin]);

  const saveCredit = async (user: AdminUser) => {
    const raw = drafts[user.id];
    const amount = Number(raw);
    if (raw === undefined || raw.trim() === "" || !Number.isFinite(amount) || amount < 0) {
      notify("Enter a non-negative amount.", "error");
      return;
    }
    try {
      await apiFetch<void>(`/admin/users/${user.id}/credit`, {
        method: "PUT",
        body: JSON.stringify({ credit_usd: amount }),
      });
      setDrafts((prev) => {
        const next = { ...prev };
        delete next[user.id];
        return next;
      });
      notify(`Credit for user ${user.id} set to $${amount.toFixed(2)}.`, "success");
      await load();
    } catch (caught) {
      notify(caught instanceof ApiError ? caught.message : "Failed to set credit.", "error");
    }
  };

  const setRole = async (user: AdminUser, role: "user" | "admin") => {
    try {
      await apiFetch<void>(`/admin/users/${user.id}/role`, {
        method: "PUT",
        body: JSON.stringify({ role }),
      });
      notify(
        role === "admin"
          ? `User ${user.id} is now an admin.`
          : `User ${user.id} is no longer an admin.`,
        "success",
      );
      await load();
    } catch (caught) {
      notify(caught instanceof ApiError ? caught.message : "Failed to change role.", "error");
    }
  };

  if (meLoading) {
    return <p className="text-sm text-foreground/60">Loading…</p>;
  }
  if (!me?.is_admin) {
    return <p className="text-sm text-foreground/60">Admin access required.</p>;
  }

  const totalPages = data ? Math.max(1, Math.ceil(data.total / PAGE_SIZE)) : 1;

  return (
    <div className="space-y-4">
      <h2 className="text-xl font-semibold">Users &amp; credit</h2>
      <form
        className="flex flex-col gap-2 sm:flex-row"
        onSubmit={(event) => {
          event.preventDefault();
          setPage(1);
          setSearch(query.trim());
        }}
      >
        <input
          className="min-h-11 w-full rounded-[var(--radius-control)] border border-border bg-background px-3 py-2 text-sm"
          onChange={(event) => setQuery(event.target.value)}
          placeholder="Search username, name, or ID"
          value={query}
        />
        <button className="rounded-[var(--radius-control)] bg-[var(--accent)] min-h-11 px-4 py-2 text-sm text-white" type="submit">
          Search
        </button>
      </form>
      {error ? <p className="text-sm text-red-500">{error}</p> : null}
      <div className="overflow-x-auto rounded-[var(--radius)] border border-border">
        <table className="w-full min-w-[40rem] text-left text-sm">
          <thead className="bg-sidebar text-xs uppercase text-foreground/60">
            <tr>
              <th className="px-3 py-2">ID</th>
              <th className="px-3 py-2">User</th>
              <th className="px-3 py-2">Role</th>
              <th className="px-3 py-2">Spent</th>
              <th className="px-3 py-2">Credit (USD)</th>
              <th className="px-3 py-2" />
            </tr>
          </thead>
          <tbody>
            {data?.users.map((user) => (
              <tr key={user.id} className="border-t border-border">
                <td className="px-3 py-2">{user.id}</td>
                <td className="px-3 py-2">
                  {user.first_name || "—"} {user.username ? `(@${user.username})` : ""}
                  <div className="text-xs text-foreground/60">tg {user.telegram_id}</div>
                </td>
                <td className="px-3 py-2">
                  <span className="mr-2">{user.role}</span>
                  {user.id === me?.id ? (
                    <span className="text-xs text-foreground/50">(you)</span>
                  ) : (
                    <button
                      className="rounded-[var(--radius-control)] border border-border px-2 py-0.5 text-xs hover:bg-background"
                      onClick={() => void setRole(user, user.role === "admin" ? "user" : "admin")}
                      type="button"
                    >
                      {user.role === "admin" ? "Remove admin" : "Make admin"}
                    </button>
                  )}
                </td>
                <td className="px-3 py-2">${user.spent_usd.toFixed(4)}</td>
                <td className="px-3 py-2">
                  <input
                    className="w-28 rounded-[var(--radius-control)] border border-border bg-background px-2 py-1"
                    inputMode="decimal"
                    onChange={(event) => setDrafts((prev) => ({ ...prev, [user.id]: event.target.value }))}
                    placeholder={user.credit_balance_usd.toFixed(2)}
                    value={drafts[user.id] ?? ""}
                  />
                  <span className="ml-2 text-xs text-foreground/60">now ${user.credit_balance_usd.toFixed(4)}</span>
                </td>
                <td className="px-3 py-2">
                  <button
                    className="rounded-[var(--radius-control)] border border-border px-3 py-1 hover:bg-background"
                    onClick={() => void saveCredit(user)}
                    type="button"
                  >
                    Set
                  </button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <div className="flex flex-wrap items-center justify-between gap-2 text-sm">
        <span className="text-foreground/60">{data?.total ?? 0} users</span>
        <div className="flex items-center gap-2">
          <button
            className="rounded-[var(--radius-control)] border border-border min-h-11 px-3 py-1 disabled:opacity-40"
            disabled={page <= 1}
            onClick={() => setPage((p) => p - 1)}
            type="button"
          >
            Prev
          </button>
          <span>
            Page {page} / {totalPages}
          </span>
          <button
            className="rounded-[var(--radius-control)] border border-border min-h-11 px-3 py-1 disabled:opacity-40"
            disabled={page >= totalPages}
            onClick={() => setPage((p) => p + 1)}
            type="button"
          >
            Next
          </button>
        </div>
      </div>
    </div>
  );
}
