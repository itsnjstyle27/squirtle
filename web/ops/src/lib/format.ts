const whole = new Intl.NumberFormat("en-IN", { style: "currency", currency: "INR", maximumFractionDigits: 0 });
const exact = new Intl.NumberFormat("en-IN", { style: "currency", currency: "INR", minimumFractionDigits: 2, maximumFractionDigits: 2 });

/** Money is integer paise everywhere; format only at the edge: ₹45, ₹27.50. */
export function rupees(paise: number): string {
  return (paise % 100 === 0 ? whole : exact).format(paise / 100);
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
