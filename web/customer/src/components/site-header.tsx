"use client";

import { ChevronDown, CircleHelp, History, LogOut, MapPin, Moon, Package, Search, ShoppingBag, Sun, TrendingUp, User as UserIcon, X } from "lucide-react";
import Link from "next/link";
import { usePathname, useRouter, useSearchParams } from "next/navigation";
import { useTheme } from "next-themes";
import { Suspense, useEffect, useRef, useState } from "react";
import { Logo } from "@/components/brand/logo";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { Input } from "@/components/ui/input";
import { Skeleton } from "@/components/ui/skeleton";
import { useDebounced } from "@/hooks/use-debounced";
import { useAuth } from "@/lib/auth";
import { useCart } from "@/lib/cart";
import { rupees } from "@/lib/format";
import { useLocation } from "@/lib/location";
import { useIsClient } from "@/lib/persisted";
import { useSuggest } from "@/lib/queries";
import { useRecentSearches } from "@/lib/recent-searches";

export function SiteHeader() {
  return (
    <header className="sticky top-0 z-40 border-b bg-background/85 backdrop-blur-md">
      <div className="mx-auto flex max-w-7xl items-center gap-3 px-4 py-2.5 md:gap-5">
        <Link href="/" className="shrink-0 rounded-lg focus-visible:ring-3 focus-visible:ring-ring/50 focus-visible:outline-none" aria-label="Squirtle home">
          <Logo className="hidden sm:inline-flex" />
          <Logo compact className="sm:hidden" />
        </Link>
        <LocationButton />
        <div className="hidden flex-1 md:block">
          <Suspense fallback={<Skeleton className="h-10 w-full" />}>
            <SearchBox />
          </Suspense>
        </div>
        <div className="ml-auto flex items-center gap-1">
          <ThemeToggle />
          <AccountMenu />
          <CartButton />
        </div>
      </div>
      <div className="px-4 pb-2.5 md:hidden">
        <Suspense fallback={<Skeleton className="h-10 w-full" />}>
          <SearchBox />
        </Suspense>
      </div>
    </header>
  );
}

function LocationButton() {
  const { location, setPickerOpen } = useLocation();
  const isClient = useIsClient();
  if (!isClient) return <Skeleton className="h-10 w-44" />;
  const svc = location?.service;
  return (
    <button
      type="button"
      onClick={() => setPickerOpen(true)}
      className="flex min-w-0 flex-col items-start rounded-lg px-1.5 py-0.5 text-left hover:bg-muted md:max-w-64"
    >
      <span className="text-sm leading-tight font-extrabold md:text-base">
        {svc?.serviceable ? `Delivery in ${svc.eta_minutes} minutes` : location ? "Not serviceable here" : "Set your location"}
      </span>
      <span className="flex max-w-full items-center gap-0.5 text-xs text-muted-foreground">
        <span className="truncate">{location ? location.label : "Choose where to deliver"}</span>
        <ChevronDown className="size-3.5 shrink-0" />
      </span>
    </button>
  );
}

const hints = ["milk", "bread", "chips", "coffee", "eggs", "bananas", "atta", "ice cream"];

function SearchBox() {
  const router = useRouter();
  const pathname = usePathname();
  const params = useSearchParams();
  const onSearchPage = pathname === "/search";
  const [value, setValue] = useState(() => (onSearchPage ? (params.get("q") ?? "") : ""));
  const [open, setOpen] = useState(false);
  const debounced = useDebounced(value, 250);
  const [hintIndex, setHintIndex] = useState(0);
  const lastPushed = useRef(value);
  const box = useRef<HTMLDivElement>(null);
  const { recent, remember, clear } = useRecentSearches();
  const suggest = useSuggest(open ? debounced : "");

  // Rotate the placeholder like the big apps do.
  useEffect(() => {
    const t = setInterval(() => setHintIndex((i) => (i + 1) % hints.length), 2500);
    return () => clearInterval(t);
  }, []);

  // Live results: navigate when the debounced text changes (not on every keystroke).
  useEffect(() => {
    const q = debounced.trim();
    if (q === lastPushed.current.trim()) return;
    lastPushed.current = debounced;
    if (q) {
      const url = `/search?q=${encodeURIComponent(q)}`;
      if (onSearchPage) router.replace(url);
      else router.push(url);
    } else if (onSearchPage) {
      router.replace("/search");
    }
  }, [debounced, onSearchPage, router]);

  // Close the dropdown on an outside click.
  useEffect(() => {
    const onDown = (e: MouseEvent) => {
      if (box.current && !box.current.contains(e.target as Node)) setOpen(false);
    };
    document.addEventListener("mousedown", onDown);
    return () => document.removeEventListener("mousedown", onDown);
  }, []);

  const go = (url: string, term?: string) => {
    if (term) remember(term);
    setOpen(false);
    router.push(url);
  };
  const searchFor = (term: string) => {
    setValue(term);
    lastPushed.current = term;
    go(`/search?q=${encodeURIComponent(term)}`, term);
  };
  const typing = value.trim().length > 0;
  const suggestions = typing ? (suggest.data?.suggestions ?? []) : [];
  const trending = suggest.data?.trending ?? [];
  const showDropdown = open && (typing ? suggestions.length > 0 : recent.length > 0 || trending.length > 0);

  return (
    <div className="relative" ref={box}>
      <form
        role="search"
        onSubmit={(e) => {
          e.preventDefault();
          if (value.trim()) searchFor(value.trim());
        }}
      >
        <Search className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground" />
        <Input
          type="search"
          value={value}
          onChange={(e) => {
            setValue(e.target.value);
            setOpen(true);
          }}
          onFocus={() => setOpen(true)}
          onKeyDown={(e) => {
            if (e.key === "Escape") setOpen(false);
          }}
          placeholder={`Search for "${hints[hintIndex]}"`}
          aria-label="Search products"
          aria-expanded={showDropdown}
          aria-controls="search-suggestions"
          autoComplete="off"
          className="h-10 rounded-xl bg-muted/60 pr-9 pl-9"
        />
        {value && (
          <button
            type="button"
            onClick={() => {
              setValue("");
              setOpen(true);
            }}
            className="absolute top-1/2 right-2 rounded p-1 text-muted-foreground hover:text-foreground"
            aria-label="Clear search"
          >
            <X className="size-4" />
          </button>
        )}
      </form>

      {showDropdown && (
        <div id="search-suggestions" className="absolute inset-x-0 top-12 z-50 overflow-hidden rounded-2xl border bg-popover p-2 text-popover-foreground shadow-xl">
          {typing ? (
            <ul aria-label="Suggestions">
              {suggestions.map((s) => (
                <li key={`${s.kind}-${s.id}`}>
                  <button
                    type="button"
                    className="flex w-full items-center gap-3 rounded-lg px-2 py-1.5 text-left text-sm hover:bg-muted"
                    onClick={() =>
                      go(
                        s.kind === "product" ? `/product/${s.id}` : s.kind === "category" ? `/category/${s.id}` : `/category/${s.category_id}?sub=${s.id}`,
                        value,
                      )
                    }
                  >
                    <span className="flex size-9 items-center justify-center rounded-lg bg-muted text-lg" aria-hidden="true">
                      {s.emoji}
                    </span>
                    <span className="min-w-0 flex-1 truncate font-medium">{s.name}</span>
                    <span className="text-xs text-muted-foreground">{s.kind === "product" ? "Product" : "Category"}</span>
                  </button>
                </li>
              ))}
            </ul>
          ) : (
            <div className="flex flex-col gap-3 p-1">
              {recent.length > 0 && (
                <div>
                  <div className="mb-1.5 flex items-center justify-between">
                    <span className="text-xs font-bold text-muted-foreground uppercase">Recent searches</span>
                    <button type="button" onClick={clear} className="text-xs font-semibold text-primary hover:underline">
                      Clear
                    </button>
                  </div>
                  <div className="flex flex-wrap gap-2">
                    {recent.map((t) => (
                      <button key={t} type="button" onClick={() => searchFor(t)} className="flex items-center gap-1 rounded-full border px-3 py-1 text-sm hover:bg-muted">
                        <History className="size-3.5 text-muted-foreground" /> {t}
                      </button>
                    ))}
                  </div>
                </div>
              )}
              {trending.length > 0 && (
                <div>
                  <span className="mb-1.5 block text-xs font-bold text-muted-foreground uppercase">Trending</span>
                  <div className="flex flex-wrap gap-2">
                    {trending.map((t) => (
                      <button key={t} type="button" onClick={() => searchFor(t)} className="flex items-center gap-1 rounded-full border px-3 py-1 text-sm hover:bg-muted">
                        <TrendingUp className="size-3.5 text-primary" /> {t}
                      </button>
                    ))}
                  </div>
                </div>
              )}
            </div>
          )}
        </div>
      )}
    </div>
  );
}

function ThemeToggle() {
  const { resolvedTheme, setTheme } = useTheme();
  const isClient = useIsClient();
  return (
    <Button
      variant="ghost"
      size="icon"
      onClick={() => setTheme(resolvedTheme === "dark" ? "light" : "dark")}
      aria-label="Toggle dark mode"
    >
      {isClient && resolvedTheme === "dark" ? <Sun /> : <Moon />}
    </Button>
  );
}

function AccountMenu() {
  const { user, openLogin, logout } = useAuth();
  const isClient = useIsClient();
  if (!isClient) return <Skeleton className="size-8" />;
  if (!user) {
    return (
      <Button variant="ghost" onClick={() => openLogin()} className="font-semibold">
        <UserIcon />
        <span className="hidden sm:inline">Login</span>
      </Button>
    );
  }
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button variant="ghost" className="font-semibold" aria-label="Account">
          <UserIcon />
          <span className="hidden max-w-28 truncate sm:inline">{user.name || "Account"}</span>
          <ChevronDown className="size-3.5" />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-52">
        <DropdownMenuLabel className="truncate font-normal text-muted-foreground">{user.email}</DropdownMenuLabel>
        <DropdownMenuSeparator />
        <DropdownMenuItem asChild>
          <Link href="/orders">
            <Package /> My orders
          </Link>
        </DropdownMenuItem>
        <DropdownMenuItem asChild>
          <Link href="/account">
            <MapPin /> Account &amp; addresses
          </Link>
        </DropdownMenuItem>
        <DropdownMenuItem asChild>
          <Link href="/help">
            <CircleHelp /> Help &amp; support
          </Link>
        </DropdownMenuItem>
        <DropdownMenuItem onClick={logout}>
          <LogOut /> Log out
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

function CartButton() {
  const { cart, setOpen } = useCart();
  const count = cart?.item_count ?? 0;
  return (
    <Button onClick={() => setOpen(true)} className="h-10 gap-2 rounded-xl px-3 font-bold" aria-label={`Cart, ${count} items`}>
      <ShoppingBag className="size-5" />
      {count > 0 ? (
        <span className="flex flex-col items-start text-xs leading-tight">
          <span>{count} item{count === 1 ? "" : "s"}</span>
          <span>{rupees(cart?.subtotal_paise ?? 0)}</span>
        </span>
      ) : (
        <span className="hidden sm:inline">My cart</span>
      )}
    </Button>
  );
}
