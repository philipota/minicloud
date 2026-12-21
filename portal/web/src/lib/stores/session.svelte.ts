import { getMe, type MeResponse } from "../api";

export const session = $state({
  me: null as MeResponse | null,
  loading: true,
  error: "" as string,
});

export async function loadSession(): Promise<void> {
  session.loading = true;
  session.error = "";
  try {
    session.me = await getMe();
  } catch (error) {
    session.error = error instanceof Error ? error.message : "Session indisponible";
  } finally {
    session.loading = false;
  }
}

export function clearSession(): void {
  session.me = null;
  session.error = "";
  session.loading = false;
}
