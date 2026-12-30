import { useTranslation } from "react-i18next";
import { Loading } from "@kipit-labs/kipitidy/loading";
import { PersonRow } from "@kipit-labs/kipitidy/person-row";
import { Section } from "@kipit-labs/kipitidy/section";

import { BlockedList } from "./blocked-list.js";
import { useErrorMessage } from "./errors.js";
import { useNamed, useNotJoined, usePicture } from "./context.js";
import { FriendButton } from "./friend-button.js";
import { useConnections } from "./hooks.js";
import { PersonLink } from "./person-link.js";
import type { Person, Relation } from "./types.gen.js";

/** The viewer's friend requests, friends and sent requests, each request with its action, then who they blocked. */
export function ConnectionsList() {
  const { t } = useTranslation("social");
  const errorMessage = useErrorMessage();
  const connections = useConnections();
  if (connections.isPending) return <Loading className="py-6" />;
  if (connections.isError)
    return (
      <p role="alert" className="text-sm text-destructive">
        {errorMessage(connections.error)}
      </p>
    );
  const c = connections.data;
  return (
    <div className="space-y-4">
      {c.incoming.length > 0 && <People title={t("connections.requests")} people={c.incoming} relation="incoming" />}
      <People
        title={c.friends.length > 0 ? t("connections.count", { count: c.friends.length }) : t("connections.title")}
        people={c.friends}
        relation="friends"
        empty={t("connections.none")}
      />
      {c.outgoing.length > 0 && <People title={t("connections.sent")} people={c.outgoing} relation="outgoing" />}
      <BlockedList />
    </div>
  );
}

function People({ title, people, relation, empty }: { title: string; people: Person[]; relation: Relation; empty?: string }) {
  const named = useNamed();
  const notJoined = useNotJoined();
  const picture = usePicture();
  return (
    <Section title={title}>
      {people.length === 0 ? (
        <p className="text-sm text-muted-foreground">{empty}</p>
      ) : (
        <ul aria-label={title} className="divide-y">
          {people.map((p) => (
            <li key={p.id} className="flex flex-wrap items-center justify-end gap-x-3 gap-y-1.5 py-1.5">
              {/* The width "Not on <app> yet" needs: with less beside them, the buttons go below. */}
              <PersonLink person={p} className="min-w-0 flex-[1_1_12rem] rounded-md outline-none focus-visible:ring-3 focus-visible:ring-ring/50">
                <PersonRow person={named(p)} src={picture(p)} meta={notJoined(p)} />
              </PersonLink>
              {/* Unfriending is on their profile, one tap away. */}
              {relation !== "friends" && <FriendButton person={p} relation={relation} />}
            </li>
          ))}
        </ul>
      )}
    </Section>
  );
}
