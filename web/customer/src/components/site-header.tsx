"use client";

import { ChevronDown, LogOut, Moon, Package, Search, ShoppingBag, Sun, User as UserIcon, X } from "lucide-react";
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

const hints = ["milk", "bread", "chips", "coffee", "eggs", "bananas"];

function SearchBox() {
  const router = useRouter();
  const pathname = usePathname();
  const params = useSearchParams();
  const onSearchPage = pathname === "/search";
  const [value, setValue] = useState(() => (onSearchPage ? (params.get("q") ?? "") : ""));
  const debounced = useDebounced(value, 300);
  const hint = hints[new Date().getMinutes() % hints.length];
  const lastPushed = useRef(value);

  // Navigate when the debounced text changes (not on every keystroke).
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

  return (
    <div className="relative">
      <Search className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground" />
      <Input
        type="search"
        value={value}
        onChange={(e) => setValue(e.target.value)}
        placeholder={`Search for "${hint}"`}
        aria-label="Search products"
        className="h-10 rounded-xl bg-muted/60 pr-9 pl-9"
      />
      {value && (
        <button
          type="button"
          onClick={() => setValue("")}
          className="absolute top-1/2 right-2 rounded p-1 text-muted-foreground hover:text-foreground"
          aria-label="Clear search"
        >
          <X className="size-4" />
        </button>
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
