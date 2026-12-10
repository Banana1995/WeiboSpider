import { ref } from "vue";

const storageKey = "ledger.mobile-privacy";

function readInitial(): boolean {
  try {
    return (
      typeof localStorage !== "undefined" &&
      localStorage.getItem(storageKey) === "1"
    );
  } catch {
    return false;
  }
}

export const privacyHidden = ref(readInitial());

export function togglePrivacy(): void {
  privacyHidden.value = !privacyHidden.value;
  try {
    if (privacyHidden.value) localStorage.setItem(storageKey, "1");
    else localStorage.removeItem(storageKey);
  } catch {
    // Ignore storage quota / privacy mode errors.
  }
}

export function maskMoney(text: string): string {
  return privacyHidden.value ? "••••" : text;
}
