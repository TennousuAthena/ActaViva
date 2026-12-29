import { events, Library, type UpdateStatus } from "./mygo";
import { fail, store } from "./ui";

// Subscribe first. A slow initial read cannot overwrite a newer progress event.
export const updates = store<UpdateStatus | null>(null);
export function watchUpdates() {
  const take = (s: UpdateStatus) => {
    if (s.revision >= (updates.get()?.revision ?? 0)) updates.set(s);
  };
  const off = events.updateChanged.on(take);
  Library.updateStatus().then(take).catch(fail);
  return off;
}

export function useUpdateBadge() {
  const state = updates.use();
  return state?.preference.enabled && state.result.state === "available" && state.phase !== "ready";
}
