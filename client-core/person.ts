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

const accountId = /^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$/;
// A company's managed account ends in an underscore and the company's short code.
const githubLogin = /^[a-z\d]+(-[a-z\d]+)*(_[a-z\d]+)?$/i;

// Whether a login may be a GitHub account's: not an email address, nor the account id that stands in for someone who left.
export const mayBeGitHubLogin = (login: string): boolean => githubLogin.test(login) && !accountId.test(login);

// Someone the directory doesn't know: shown by the login the caller holds, or in words when it holds an account's id.
// One object per key, so a memoized row authored by them doesn't re-render on every lookup.
export const unknownPerson = (key: string, words = "a former member"): Person => {
  const known = unknownPeople.get(words + key);
  if (known) return known;
  const person = { user_id: key, login: key, display_name: accountId.test(key) ? words : "", avatar_url: "" };
  unknownPeople.set(words + key, person);
  return person;
};

// Some records hold user ids and some logins, so either resolves.
const listed = (people: Person[] | undefined, key: string) => people?.find((p) => p.user_id === key || p.login === key);

// Someone who left, or a member whose list isn't loaded yet.
const unlistedWords = (people: Person[] | undefined) => (people ? "a former member" : "a member");

export const findPerson = (people: Person[] | undefined, key: string): Person =>
  listed(people, key) ?? unknownPerson(key, unlistedWords(people));

// The one rule for naming a person: their display name, else their login.
export const personLabel = (person: Person): string => person.display_name || person.login;

// Names a member by user id from the workspace's people, and someone who has left it in words, never by their id.
export const memberName = (people: Person[] | undefined, userId: string): string => {
  const person = listed(people, userId);
  return person ? personLabel(person) : unlistedWords(people);
};

// A flag is two characters that only draw one together.
const FIRST = /^[\u{1F1E6}-\u{1F1FF}]{2}|^./su;

// Up to two initials, one per word: "Jane Doe" is JD, "Jean-Luc Picard" JP, and a bare login one letter.
export const initials = (name: string) =>
  name
    .split(/\s+/)
    .filter(Boolean)
    .slice(0, 2)
    .map((word) => FIRST.exec(word)?.[0].toUpperCase() ?? "")
    .join("");
