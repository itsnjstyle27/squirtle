"use client";

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { ChevronRight, CircleHelp, Loader2, LogOut, MapPin, Package, Pencil, Plus, Trash2 } from "lucide-react";
import Link from "next/link";
import { useState } from "react";
import { toast } from "sonner";
import { AddressDialog } from "@/components/address-dialog";
import { formatAddress } from "@/components/bill-card";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Skeleton } from "@/components/ui/skeleton";
import { api } from "@/lib/api";
import { useAuth } from "@/lib/auth";
import { useIsClient } from "@/lib/persisted";
import type { Address, User } from "@/lib/types";

export function AccountView() {
  const isClient = useIsClient();
  const { user, openLogin, logout, updateUser } = useAuth();
  const qc = useQueryClient();
  const [name, setName] = useState<string | null>(null);
  const [editing, setEditing] = useState<Address | null>(null);
  const [formOpen, setFormOpen] = useState(false);

  const addresses = useQuery({
    queryKey: ["addresses", user?.id],
    queryFn: () => api<{ addresses: Address[] }>("/v1/me/addresses").then((r) => r.addresses),
    enabled: !!user,
  });
  const saveName = useMutation({
    mutationFn: (n: string) => api<User>("/v1/me", { method: "PATCH", json: { name: n } }),
    onSuccess: (u) => {
      updateUser(u);
      setName(null);
      toast.success("Name updated");
    },
  });
  const remove = useMutation({
    mutationFn: (id: string) => api(`/v1/me/addresses/${id}`, { method: "DELETE" }),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ["addresses"] });
      toast.success("Address deleted");
    },
  });

  if (!isClient) return <Skeleton className="mx-auto h-64 max-w-2xl" />;
  if (!user) {
    return (
      <div className="flex flex-col items-center gap-3 py-20 text-center">
        <p>Sign in to manage your account.</p>
        <Button onClick={() => openLogin()}>Sign in</Button>
      </div>
    );
  }

  return (
    <div className="mx-auto flex max-w-2xl flex-col gap-4">
      <h1 className="text-2xl font-extrabold">My account</h1>

      <section className="rounded-2xl border bg-card p-4">
        <span className="text-xs font-bold text-muted-foreground uppercase">Profile</span>
        {name === null ? (
          <div className="mt-1 flex items-center justify-between gap-3">
            <span>
              <b className="block text-lg">{user.name || "Add your name"}</b>
              <span className="text-sm text-muted-foreground">{user.email}</span>
            </span>
            <Button variant="outline" size="sm" onClick={() => setName(user.name)}>
              <Pencil /> Edit
            </Button>
          </div>
        ) : (
          <form
            className="mt-2 flex gap-2"
            onSubmit={(e) => {
              e.preventDefault();
              if (name.trim()) saveName.mutate(name.trim());
            }}
          >
            <Input autoFocus value={name} maxLength={80} onChange={(e) => setName(e.target.value)} aria-label="Your name" />
            <Button type="submit" disabled={!name.trim() || saveName.isPending}>
              {saveName.isPending && <Loader2 className="animate-spin" />} Save
            </Button>
            <Button type="button" variant="ghost" onClick={() => setName(null)}>
              Cancel
            </Button>
          </form>
        )}
      </section>

      <section className="rounded-2xl border bg-card p-4" aria-labelledby="addr-heading">
        <div className="mb-3 flex items-center justify-between">
          <h2 id="addr-heading" className="font-extrabold">
            Saved addresses
          </h2>
          <Button
            variant="outline"
            size="sm"
            onClick={() => {
              setEditing(null);
              setFormOpen(true);
            }}
          >
            <Plus /> Add new
          </Button>
        </div>
        {addresses.isLoading ? (
          <Skeleton className="h-20" />
        ) : !addresses.data?.length ? (
          <p className="text-sm text-muted-foreground">No saved addresses yet.</p>
        ) : (
          <ul className="flex flex-col divide-y">
            {addresses.data.map((a) => (
              <li key={a.id} className="flex items-start gap-3 py-3">
                <MapPin className="mt-0.5 size-5 shrink-0 text-primary" />
                <span className="min-w-0 flex-1">
                  <b className="block text-sm">{a.label}</b>
                  <span className="text-xs text-muted-foreground">{formatAddress(a)}</span>
                  {a.receiver_name && (
                    <span className="block text-xs text-muted-foreground">
                      For {a.receiver_name} {a.receiver_phone && `(${a.receiver_phone})`}
                    </span>
                  )}
                </span>
                <Button
                  variant="ghost"
                  size="icon"
                  aria-label={`Edit ${a.label} address`}
                  onClick={() => {
                    setEditing(a);
                    setFormOpen(true);
                  }}
                >
                  <Pencil />
                </Button>
                <Button
                  variant="ghost"
                  size="icon"
                  aria-label={`Delete ${a.label} address`}
                  onClick={() => {
                    if (window.confirm(`Delete the ${a.label} address?`)) remove.mutate(a.id);
                  }}
                >
                  <Trash2 />
                </Button>
              </li>
            ))}
          </ul>
        )}
      </section>

      <nav className="flex flex-col divide-y rounded-2xl border bg-card" aria-label="Account">
        <AccountLink href="/orders" icon={<Package className="size-5" />} label="My orders" />
        <AccountLink href="/help" icon={<CircleHelp className="size-5" />} label="Help & support" />
        <button type="button" onClick={logout} className="flex items-center gap-3 p-4 text-left text-sm font-semibold text-destructive hover:bg-muted">
          <LogOut className="size-5" /> Log out
        </button>
      </nav>

      <AddressDialog open={formOpen} onOpenChange={setFormOpen} address={editing} />
    </div>
  );
}

function AccountLink({ href, icon, label }: { href: string; icon: React.ReactNode; label: string }) {
  return (
    <Link href={href} className="flex items-center gap-3 p-4 text-sm font-semibold hover:bg-muted">
      <span className="text-primary">{icon}</span>
      <span className="flex-1">{label}</span>
      <ChevronRight className="size-4 text-muted-foreground" />
    </Link>
  );
}
