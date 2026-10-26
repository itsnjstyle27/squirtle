const whole = new Intl.NumberFormat("en-IN", { style: "currency", currency: "INR", maximumFractionDigits: 0 });
const exact = new Intl.NumberFormat("en-IN", { style: "currency", currency: "INR", minimumFractionDigits: 2, maximumFractionDigits: 2 });

/** Money is integer paise everywhere; format only at the edge: ₹45, ₹27.50. */
export function rupees(paise: number): string {
  return (paise % 100 === 0 ? whole : exact).format(paise / 100);
}

export function discountPercent(price: number, mrp: number): number {
  if (mrp <= price) return 0;
  return Math.round(((mrp - price) / mrp) * 100);
}

function hue(id: string): number {
  let h = 0;
  for (const c of id) h = (h * 31 + c.charCodeAt(0)) % 360;
  return h;
}

/**
 * Per-category tile colours as CSS variables: a soft pastel in light mode and
 * a deep tone in dark mode. Use with the `tile` class (globals.css).
 */
export function tileVars(id: string): React.CSSProperties {
  const h = hue(id);
  return { "--tile": `oklch(0.95 0.045 ${h})`, "--tile-dark": `oklch(0.3 0.05 ${h})` } as React.CSSProperties;
}

export function shortId(id: string): string {
  return id.slice(-6).toUpperCase();
}
