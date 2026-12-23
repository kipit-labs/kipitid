import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { useRequest, useSocial } from "./context.js";
import type { Comment, Connections, Person, Profile, RelationReply } from "./types.gen.js";

// Everything under one prefix: a friendship change can alter any of it.
export const socialKeys = {
  all: ["social"] as const,
  connections: () => ["social", "connections"] as const,
  blocks: () => ["social", "blocks"] as const,
  profile: (id: string) => ["social", "profile", id] as const,
  comments: (path: string) => ["social", "comments", path] as const,
};

// Errors show where they happen; this keeps an app's global mutation error toast (meta.error) quiet.
const meta = { error: false } as const;

/** The viewer's friends and pending requests. */
export function useConnections() {
  const { apiBase } = useSocial();
  const request = useRequest();
  return useQuery({
    queryKey: socialKeys.connections(),
    queryFn: () => request<Connections>(`${apiBase}/connections`, {}),
  });
}

/** A person as the viewer sees them; idle while id is undefined. */
export function useProfile(id: string | undefined) {
  const { apiBase } = useSocial();
  const request = useRequest();
  return useQuery({
    queryKey: socialKeys.profile(id ?? ""),
    queryFn: () => request<Profile>(`${apiBase}/people/${encodeURIComponent(id!)}`, {}),
    enabled: !!id,
  });
}

function usePersonMutation<T>(type: "friend" | "block", fn: (url: string) => Promise<T>) {
  const { apiBase, onChange } = useSocial();
  const qc = useQueryClient();
  return useMutation({
    meta,
    mutationFn: (personId: string) => fn(`${apiBase}/${type}s/${encodeURIComponent(personId)}`),
    onSuccess: (_data, personId) => {
      void qc.invalidateQueries({ queryKey: socialKeys.all });
      onChange?.({ type, personId });
    },
  });
}

/** Sends a friend request, or accepts theirs; resolves to the new relation. */
export function useAddFriend() {
  const request = useRequest();
  return usePersonMutation("friend", (url) => request<RelationReply>(url, { method: "PUT" }).then((r) => r.relation));
}

/** Unfriends, cancels a sent request or declines a received one. */
export function useRemoveFriend() {
  const request = useRequest();
  return usePersonMutation("friend", (url) => request<void>(url, { method: "DELETE" }));
}

/** The people the viewer blocked, newest first. */
export function useBlocks() {
  const { apiBase } = useSocial();
  const request = useRequest();
  return useQuery({ queryKey: socialKeys.blocks(), queryFn: () => request<Person[]>(`${apiBase}/blocks`, {}) });
}

/** Blocks a person: their friendship ends, and nobody is told. */
export function useBlock() {
  const request = useRequest();
  return usePersonMutation("block", (url) => request<void>(url, { method: "PUT" }));
}

export function useUnblock() {
  const request = useRequest();
  return usePersonMutation("block", (url) => request<void>(url, { method: "DELETE" }));
}

function useItemMutation<V, T>(path: string, type: "kudos" | "comment", fn: (v: V) => Promise<T>) {
  const { onChange } = useSocial();
  const qc = useQueryClient();
  return useMutation({
    meta,
    mutationFn: fn,
    onSuccess: () => {
      if (type === "comment") void qc.invalidateQueries({ queryKey: socialKeys.comments(path) });
      onChange?.({ type, path });
    },
  });
}

/** Gives (true) or takes back (false) the viewer's kudos on the item at path, e.g. "/api/hikes/42". */
export function useKudos(path: string) {
  const request = useRequest();
  return useItemMutation(path, "kudos", (on: boolean) => request<void>(`${path}/kudos`, { method: on ? "PUT" : "DELETE" }));
}

/** The comments on the item at path, oldest first. */
export function useComments(path: string) {
  const request = useRequest();
  return useQuery({ queryKey: socialKeys.comments(path), queryFn: () => request<Comment[]>(`${path}/comments`, {}) });
}

export function usePostComment(path: string) {
  const request = useRequest();
  return useItemMutation(path, "comment", (body: string) =>
    request<Comment>(`${path}/comments`, { method: "POST", body: JSON.stringify({ body }) }),
  );
}

export function useDeleteComment(path: string) {
  const request = useRequest();
  return useItemMutation(path, "comment", (commentId: string) =>
    request<void>(`${path}/comments/${encodeURIComponent(commentId)}`, { method: "DELETE" }),
  );
}
