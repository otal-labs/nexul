// Mirrors internal/tenancy/model.go's Person: all any member of a workspace sees of another.
export interface Person {
  user_id: string;
  login: string;
  // The name they chose, else their sign-in account's name; empty when neither exists.
  display_name: string;
  // An https URL, or a /api/people/... path that needs the session to load.
  avatar_url: string;
  // The sign-in accounts and the names others know them by, so nobody is shown by an email login.
  providers?: string[];
  usernames?: Partial<Record<string, string>> | undefined;
  // Set on an Owner of the workspace the directory lists, so someone with no role knows who to ask.
  owner?: boolean;
}

export interface PeopleList {
  people: Person[];
}

const unknownPeople = new Map<string, Person>();

// Someone the directory doesn't know (a former member, a bot): shown by whatever id or login the caller holds.
// One object per key, so a memoized row authored by them doesn't re-render on every lookup.
export const unknownPerson = (key: string): Person => {
  const known = unknownPeople.get(key);
  if (known) return known;
  const person = { user_id: key, login: key, display_name: "", avatar_url: "" };
  unknownPeople.set(key, person);
  return person;
};

// The one rule for naming a person: their display name, else their login.
export const personLabel = (person: Person): string => person.display_name || person.login;

// Names a member by user id from the workspace's people, and someone who has left it in words, never by their id.
export const memberName = (people: Person[] | undefined, userId: string): string => {
  if (!people) return "a member";
  const person = people.find((p) => p.user_id === userId);
  return person ? personLabel(person) : "a former member";
};

// Up to two initials, one per word: "Jane Doe" is JD, "Jean-Luc Picard" JP, and a bare login one letter.
export const initials = (name: string) =>
  name
    .split(/\s+/)
    .filter(Boolean)
    .slice(0, 2)
    .map((word) => word[0]?.toUpperCase() ?? "")
    .join("");
