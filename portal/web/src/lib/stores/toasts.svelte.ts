export type ToastKind = "success" | "error" | "info";

export interface ToastItem {
  id: number;
  kind: ToastKind;
  message: string;
}

export const toastState = $state({ items: [] as ToastItem[] });

let nextId = 1;

export function pushToast(message: string, kind: ToastKind = "success", duration = 4500): void {
  const id = nextId++;
  toastState.items = [...toastState.items, { id, kind, message }];
  if (typeof window !== "undefined") {
    window.setTimeout(() => dismissToast(id), duration);
  }
}

export function dismissToast(id: number): void {
  toastState.items = toastState.items.filter((item) => item.id !== id);
}
