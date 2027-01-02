# Achievement Notifications Design

Status: approved 2027-01-02.

## Intent

A user who unlocks an achievement gets points but is never told. Tell them in the app and through the
bot, so the reward is noticed and brings them back. `unlock.granted` is already published on every
unlock; nothing listens to it.

## Behaviour

- New type `achievement`, on by default, with its own switch. `allow_notifications = false` mutes the
  bot only, as for every other type.
- Unread achievements share one card. The bot writes only when the card appears; later ones update it
  silently. Reading the card closes it, and the next unlock opens a new one.
- One achievement notifies a user once, also when its event is handled again.
- The card has no people: `actors` is empty and there is no `actorId`. `subject` is the title of the
  latest achievement, `count` is how many are in the card.
- The card and the "Открыть" button lead to `/achievements`.
- Achievements unlocked before the release are not announced.

| Count | Russian | English |
|---|---|---|
| 1 | Получено достижение «X» | Achievement unlocked: “X” |
| 3 | Получено достижение «X» и ещё 2 | Achievement unlocked: “X” and 2 more |

## Approaches

1. **One card while unread (picked).** The same rule as likes: a first review unlocks two achievements
   at once and must not send two messages. Cost: no push while an older card is unread.
2. A card and a push per achievement: nothing is missed, but several messages arrive in a row.
3. In the app only: easy to overlook.

## Constraints

- Notifications currently drop events without another person as the actor; achievements have none.
- Modules talk through contracts: the title travels in `unlock.granted`, so notifications neither read
  gamification tables nor need a lookup.
- Frontend work is described in `docs/frontend-achievement-notifications.md`, not done here.

## Left out

Russian achievement titles (they are English everywhere today), points in the text, and news about the
reward set for unlocking everything.
