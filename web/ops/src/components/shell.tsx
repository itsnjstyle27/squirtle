"use client";

import { MutationCache, QueryClient, QueryClientProvider, useQuery } from "@tanstack/react-query";
import { Activity, Bike, KeyRound, Loader2, LogOut, Moon, Smartphone, Store as StoreIcon, Sun } from "lucide-react";
import Link from "next/link";
import { usePathname } from "next/navigation";
import { ThemeProvider, useTheme } from "next-themes";
import { useState, type FormEvent, type ReactNode } from "react";
import { toast } from "sonner";
import { LogoMark } from "@/components/brand/logo";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Skeleton } from "@/components/ui/skeleton";
import { Toaster } from "@/components/ui/sonner";
import { TooltipProvider } from "@/components/ui/tooltip";
import { LiveProvider, useLiveConnected } from "@/lib/live";
import { useIsClient } from "@/lib/persisted";
import { ALL_STORES, SessionProvider, useSession, useStoresQueryFn } from "@/lib/session";
import { cn } from "@/lib/utils";

export function Shell({ children }: { children: ReactNode }) {
  const [client] = useState(
    () =>
      new QueryClient({
        defaultOptions: { queries: { refetchOnWindowFocus: false, retry: 1 } },
        mutationCache: new MutationCache({ onError: (err) => toast.error(err instanceof Error ? err.message : "Action failed") }),
      }),
  );
  return (
    <ThemeProvider attribute="class" defaultTheme="system" enableSystem disableTransitionOnChange>
      <QueryClientProvider client={client}>
        <TooltipProvider delayDuration={300}>
          <SessionProvider>
            <Gate>{children}</Gate>
          </SessionProvider>
        </TooltipProvider>
        <Toaster position="top-center" richColors closeButton />
      </QueryClientProvider>
    </ThemeProvider>
  );
}

function Gate({ children }: { children: ReactNode }) {
  const isClient = useIsClient();
  const { user, storeId } = useSession();
  if (!isClient) return <Skeleton className="m-6 h-[80vh] rounded-3xl" />;
  if (!user) return <LoginScreen />;
  return (
    <LiveProvider storeId={storeId === ALL_STORES ? null : storeId} enabled={!!user}>
      <div className="flex min-h-screen">
        <Sidebar />
        <div className="flex min-w-0 flex-1 flex-col">
          <TopBar />
          <main className="flex-1 p-4 md:p-6">{children}</main>
        </div>
      </div>
    </LiveProvider>
  );
}

const nav = [
  { href: "/", label: "Store floor", icon: StoreIcon },
  { href: "/riders", label: "Riders", icon: Bike },
  { href: "/rider", label: "Rider app", icon: Smartphone },
  { href: "/system", label: "System", icon: Activity },
];

function Sidebar() {
  const path = usePathname();
  return (
    <aside className="sticky top-0 hidden h-screen w-56 shrink-0 flex-col gap-1 border-r bg-card p-3 md:flex">
      <Link href="/" className="mb-4 flex items-center gap-2 px-2 py-1">
        <LogoMark className="size-8" />
        <span className="leading-tight">
          <b className="block">squirtle</b>
          <span className="text-xs text-muted-foreground">Ops console</span>
        </span>
      </Link>
      {nav.map((n) => (
        <Link
          key={n.href}
          href={n.href}
          className={cn(
            "flex items-center gap-2 rounded-lg px-3 py-2 text-sm font-medium hover:bg-muted",
            path === n.href && "bg-accent font-semibold text-accent-foreground",
          )}
        >
          <n.icon className="size-4" /> {n.label}
        </Link>
      ))}
      <div className="mt-auto flex flex-col gap-1 text-xs text-muted-foreground">
        <a className="rounded px-3 py-1 hover:bg-muted" href="http://localhost:16686" target="_blank" rel="noreferrer">
          Jaeger traces ↗
        </a>
        <a className="rounded px-3 py-1 hover:bg-muted" href="http://localhost:3030" target="_blank" rel="noreferrer">
          Grafana ↗
        </a>
      </div>
    </aside>
  );
}

function TopBar() {
  const { user, logout, storeId, setStoreId } = useSession();
  const connected = useLiveConnected();
  const { resolvedTheme, setTheme } = useTheme();
  const path = usePathname();
  const stores = useQuery({ queryKey: ["stores"], queryFn: useStoresQueryFn(), staleTime: Infinity });

  return (
    <header className="sticky top-0 z-30 flex flex-wrap items-center gap-3 border-b bg-background/85 px-4 py-2.5 backdrop-blur md:px-6">
      <nav className="flex gap-1 md:hidden">
        {nav.map((n) => (
          <Link key={n.href} href={n.href} className={cn("rounded-lg p-2", path === n.href && "bg-accent")} aria-label={n.label}>
            <n.icon className="size-4" />
          </Link>
        ))}
      </nav>
      <Select value={storeId} onValueChange={setStoreId}>
        <SelectTrigger className="w-56" aria-label="Store">
          <SelectValue placeholder="Choose a store" />
        </SelectTrigger>
        <SelectContent>
          <SelectItem value={ALL_STORES}>🏬 All stores</SelectItem>
          {(stores.data ?? []).map((s) => (
            <SelectItem key={s.id} value={s.id}>
              🏬 {s.name}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
      <span className="flex items-center gap-1.5 text-xs text-muted-foreground" aria-live="polite">
        <span className={cn("size-2 rounded-full", connected ? "bg-success" : "animate-pulse bg-fizz")} />
        {connected ? "Live" : "Reconnecting…"}
      </span>
      <div className="ml-auto flex items-center gap-1">
        <Button variant="ghost" size="icon" onClick={() => setTheme(resolvedTheme === "dark" ? "light" : "dark")} aria-label="Toggle dark mode">
          {resolvedTheme === "dark" ? <Sun /> : <Moon />}
        </Button>
        <span className="hidden text-sm text-muted-foreground sm:inline">{user?.email}</span>
        <Button variant="ghost" size="icon" onClick={logout} aria-label="Log out">
          <LogOut />
        </Button>
      </div>
    </header>
  );
}

function LoginScreen() {
  const { requestCode, verify } = useSession();
  const [email, setEmail] = useState("ops@squirtle.dev");
  const [code, setCode] = useState("");
  const [sent, setSent] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  async function submit(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError(null);
    try {
      if (!sent) {
        const dev = await requestCode(email);
        if (dev) setCode(dev);
        setSent(true);
      } else {
        await verify(email, code);
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : "Sign-in failed");
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className="flex min-h-screen items-center justify-center bg-[radial-gradient(circle_at_top,var(--accent),transparent_60%)] p-4">
      <form onSubmit={submit} className="flex w-full max-w-sm flex-col gap-3 rounded-3xl border bg-card p-6 shadow-lg">
        <LogoMark className="size-11" />
        <h1 className="text-xl font-extrabold">Squirtle ops console</h1>
        <p className="text-sm text-muted-foreground">Store staff only. In dev mode the one-time code is filled in for you.</p>
        <Input type="email" value={email} onChange={(e) => setEmail(e.target.value)} disabled={sent} aria-label="Email" required />
        {sent && (
          <div className="relative">
            <KeyRound className="absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground" />
            <Input value={code} onChange={(e) => setCode(e.target.value)} className="pl-9 font-mono tracking-widest" aria-label="One-time code" required />
          </div>
        )}
        {error && (
          <p className="text-sm text-destructive" role="alert">
            {error}
          </p>
        )}
        <Button type="submit" size="lg" disabled={busy}>
          {busy && <Loader2 className="animate-spin" />}
          {sent ? "Sign in" : "Send code"}
        </Button>
      </form>
    </div>
  );
}
