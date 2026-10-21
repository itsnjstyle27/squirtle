"use client";

import { KeyRound, Loader2, Mail, Sparkles } from "lucide-react";
import { useState, type FormEvent } from "react";
import { toast } from "sonner";
import { LogoMark } from "@/components/brand/logo";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { useAuth } from "@/lib/auth";

export function LoginDialog() {
  const { loginOpen, closeLogin, requestCode, verify } = useAuth();
  const [step, setStep] = useState<"email" | "code">("email");
  const [email, setEmail] = useState("");
  const [code, setCode] = useState("");
  const [devCode, setDevCode] = useState<string | undefined>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  function reset() {
    setStep("email");
    setCode("");
    setDevCode(undefined);
    setError(null);
  }

  async function sendCode(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError(null);
    try {
      const res = await requestCode(email);
      setDevCode(res.devCode);
      setStep("code");
    } catch (err) {
      setError(err instanceof Error ? err.message : "Couldn't send a code");
    } finally {
      setBusy(false);
    }
  }

  async function submitCode(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError(null);
    try {
      const user = await verify(email, code);
      toast.success(user.name ? `Welcome back, ${user.name}` : "You're signed in");
      reset();
      closeLogin(true);
    } catch (err) {
      setError(err instanceof Error ? err.message : "That code didn't work");
    } finally {
      setBusy(false);
    }
  }

  return (
    <Dialog
      open={loginOpen}
      onOpenChange={(open) => {
        if (!open) {
          reset();
          closeLogin(false);
        }
      }}
    >
      <DialogContent className="sm:max-w-sm">
        <DialogHeader className="items-center text-center">
          <LogoMark className="mb-1 size-11" />
          <DialogTitle>{step === "email" ? "Sign in to Squirtle" : "Enter your code"}</DialogTitle>
          <DialogDescription>
            {step === "email" ? "We'll send a one-time code to your email." : `We sent a 6-digit code to ${email}.`}
          </DialogDescription>
        </DialogHeader>

        {step === "email" ? (
          <form onSubmit={sendCode} className="flex flex-col gap-3">
            <Label htmlFor="login-email" className="sr-only">
              Email
            </Label>
            <div className="relative">
              <Mail className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground" />
              <Input
                id="login-email"
                type="email"
                required
                autoFocus
                autoComplete="email"
                placeholder="you@example.com"
                value={email}
                onChange={(e) => setEmail(e.target.value)}
                className="h-10 pl-9"
              />
            </div>
            {error && <p className="text-sm text-destructive" role="alert">{error}</p>}
            <Button type="submit" size="lg" disabled={busy} className="h-10">
              {busy && <Loader2 className="animate-spin" />}
              Send code
            </Button>
          </form>
        ) : (
          <form onSubmit={submitCode} className="flex flex-col gap-3">
            {devCode && (
              <button
                type="button"
                onClick={() => setCode(devCode)}
                className="flex items-center gap-2 rounded-lg border border-dashed border-fizz/60 bg-fizz-soft px-3 py-2 text-left text-sm"
              >
                <Sparkles className="size-4 shrink-0 text-fizz" />
                <span>
                  Dev mode: your code is <b className="font-mono tracking-widest">{devCode}</b>. Tap to fill.
                </span>
              </button>
            )}
            <Label htmlFor="login-code" className="sr-only">
              Code
            </Label>
            <div className="relative">
              <KeyRound className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground" />
              <Input
                id="login-code"
                inputMode="numeric"
                autoComplete="one-time-code"
                required
                autoFocus
                maxLength={6}
                placeholder="123456"
                value={code}
                onChange={(e) => setCode(e.target.value.replace(/\D/g, ""))}
                className="h-10 pl-9 font-mono tracking-[0.4em]"
              />
            </div>
            {error && <p className="text-sm text-destructive" role="alert">{error}</p>}
            <Button type="submit" size="lg" disabled={busy || code.length !== 6} className="h-10">
              {busy && <Loader2 className="animate-spin" />}
              Verify and continue
            </Button>
            <Button type="button" variant="ghost" size="sm" onClick={reset}>
              Use a different email
            </Button>
          </form>
        )}
      </DialogContent>
    </Dialog>
  );
}
