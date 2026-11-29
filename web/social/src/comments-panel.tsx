import { Trash2 } from "lucide-react";
import { useEffect, useState, type FormEvent, type KeyboardEvent } from "react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import { Button } from "@kipit-labs/kipitidy/button";
import { FloatingTextarea } from "@kipit-labs/kipitidy/floating-textarea";
import { Loading } from "@kipit-labs/kipitidy/loading";
import { PersonAvatar } from "@kipit-labs/kipitidy/person-avatar";
import { Section } from "@kipit-labs/kipitidy/section";

import { useLink, useNamed, useSocial } from "./context.js";
import { useErrorMessage } from "./errors.js";
import { useComments, useDeleteComment, usePostComment } from "./hooks.js";
import { PersonLink } from "./person-link.js";
import { MaxComment, type Comment } from "./types.gen.js";

export type CommentsPanelProps = {
  /** The item's API path, e.g. "/api/hikes/42". */
  path: string;
  /** The item's owner, who may delete any comment on it. */
  ownerId: string;
  /** The section's anchor: reached through #<id>, the page scrolls to it once drawn. */
  id?: string;
};

/** An item's comments, oldest first, and a box to add one. */
export function CommentsPanel({ path, ownerId, id = "comments" }: CommentsPanelProps) {
  const { t } = useTranslation("social");
  const { viewerId, signInHref, appName } = useSocial();
  const errorMessage = useErrorMessage();
  const comments = useComments(path);
  const signIn = useLink(signInHref ?? "");
  // A link to #comments lands here before the page has drawn: scroll once it has.
  useEffect(() => {
    if (location.hash === `#${id}`) document.getElementById(id)?.scrollIntoView();
  }, [id]);

  return (
    <Section id={id} title={t("comments.title")}>
      {comments.isPending ? (
        <Loading className="py-4" />
      ) : comments.isError ? (
        <p role="alert" className="text-sm text-destructive">
          {errorMessage(comments.error)}
        </p>
      ) : comments.data.length === 0 ? (
        <p className="text-sm text-muted-foreground">{t("comments.none")}</p>
      ) : (
        <ul className="space-y-3" aria-label={t("comments.title")}>
          {comments.data.map((c) => (
            <CommentRow key={c.id} comment={c} path={path} ownerId={ownerId} />
          ))}
        </ul>
      )}
      {viewerId !== undefined ? (
        <Composer path={path} />
      ) : (
        signInHref && (
          <a {...signIn} className="block text-sm font-medium underline underline-offset-4">
            {t("comments.signIn", { app: appName })}
          </a>
        )
      )}
    </Section>
  );
}

function CommentRow({ comment: c, path, ownerId }: { comment: Comment; path: string; ownerId: string }) {
  const { t, i18n } = useTranslation("social");
  const { viewerId } = useSocial();
  const errorMessage = useErrorMessage();
  const remove = useDeleteComment(path);
  const author = useNamed()(c.author);
  const canDelete = viewerId !== undefined && (c.author.id === viewerId || ownerId === viewerId);
  const when = new Intl.DateTimeFormat(i18n.language, { dateStyle: "medium", timeStyle: "short" }).format(new Date(c.createdAt));
  return (
    <li className="flex gap-3">
      <PersonLink person={c.author} tabIndex={-1} aria-hidden>
        <PersonAvatar person={author} size="sm" />
      </PersonLink>
      <div className="min-w-0 flex-1">
        <p className="text-sm">
          <PersonLink person={c.author} className="font-medium underline-offset-4 hover:underline">
            {author.name}
          </PersonLink>{" "}
          {c.author.id === ownerId && (
            <span className="rounded bg-primary px-1 text-[10px] text-primary-foreground uppercase">{t("comments.author")}</span>
          )}{" "}
          <time dateTime={c.createdAt} className="text-xs text-muted-foreground">
            {when}
          </time>
        </p>
        <p className="text-sm break-words whitespace-pre-line">{c.body}</p>
      </div>
      {canDelete && (
        <Button
          variant="ghost"
          size="icon-sm"
          aria-label={t("comments.delete")}
          title={t("comments.delete")}
          loading={remove.isPending}
          onClick={() => remove.mutate(c.id, { onError: (err) => toast.error(errorMessage(err, t("comments.deleteFailed"))) })}
        >
          <Trash2 />
        </Button>
      )}
    </li>
  );
}

function Composer({ path }: { path: string }) {
  const { t } = useTranslation("social");
  const errorMessage = useErrorMessage();
  const post = usePostComment(path);
  const [body, setBody] = useState("");

  function send(e?: FormEvent) {
    e?.preventDefault();
    if (!body.trim() || post.isPending) return;
    post.mutate(body, { onSuccess: () => setBody("") });
  }
  // Enter sends, Shift+Enter starts a new line.
  function onKeyDown(e: KeyboardEvent<HTMLTextAreaElement>) {
    if (e.key === "Enter" && !e.shiftKey && !e.nativeEvent.isComposing) {
      e.preventDefault();
      send();
    }
  }
  return (
    <form className="space-y-2" onSubmit={send}>
      <FloatingTextarea
        label={t("comments.add")}
        maxLength={MaxComment}
        value={body}
        onChange={(e) => setBody(e.target.value)}
        onKeyDown={onKeyDown}
        aria-invalid={post.isError || undefined}
      />
      {post.isError && (
        <p role="alert" className="text-sm text-destructive">
          {errorMessage(post.error, t("comments.postFailed"))}
        </p>
      )}
      <Button type="submit" size="sm" loading={post.isPending} disabled={!body.trim()}>
        {t("comments.post")}
      </Button>
    </form>
  );
}
