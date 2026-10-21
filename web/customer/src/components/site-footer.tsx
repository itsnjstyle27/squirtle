import { LogoMark } from "@/components/brand/logo";

export function SiteFooter() {
  return (
    <footer className="mt-16 border-t bg-muted/40">
      <div className="mx-auto flex max-w-7xl flex-col gap-3 px-4 py-8 pb-24 text-sm text-muted-foreground md:flex-row md:items-center md:justify-between md:pb-8">
        <div className="flex items-center gap-2">
          <LogoMark className="size-7" />
          <span>
            <b className="text-foreground">Squirtle</b> is a microservices learning project. Payments, riders and GPS are simulated.
          </span>
        </div>
        <div className="flex gap-4">
          <a className="hover:text-foreground" href="http://localhost:16686" target="_blank" rel="noreferrer">
            Traces
          </a>
          <a className="hover:text-foreground" href="http://localhost:3030" target="_blank" rel="noreferrer">
            Dashboards
          </a>
        </div>
      </div>
    </footer>
  );
}
