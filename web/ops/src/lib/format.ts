const inr = new Intl.NumberFormat("en-IN", {
  style: "currency",
  currency: "INR",
  maximumFractionDigits: 2,
  minimumFractionDigits: 0,
});

const exact = new Intl.NumberFormat("en-IN", { style: "currency", currency: "INR", minimumFractionDigits: 2, maximumFractionDigits: 2 });

/** Money is integer paise everywhere; format only at the edge: ₹45, ₹27.50. */
export function rupees(paise: number): string {
  if (paise % 100 !== 0) return exact.format(paise / 100);
  return inr.format(paise / 100);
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

export const INSTRUCTION_LABELS: Record<string, string> = {
  no_bell: "Avoid ringing the bell",
  leave_at_door: "Leave at the door",
  leave_with_guard: "Leave with security",
  no_call: "Avoid calling",
  pet_at_home: "Pet at home",
};

/** Door details in one line: flat, floor, area, landmark. */
export function doorAddress(t: { address_house: string; address_floor: string; address_line: string; address_landmark: string }): string {
  return [t.address_house, t.address_floor && `Floor ${t.address_floor}`, t.address_line, t.address_landmark && `Near ${t.address_landmark}`]
    .filter(Boolean)
    .join(", ");
}
