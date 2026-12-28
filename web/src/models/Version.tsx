export interface VersionLatest {
  version: string;
  url: string;
}

export interface VersionChange {
  version: string;
  url: string;
  notes: string[];
}

export interface Version {
  version: string;
  channel: string;
  latest: VersionLatest | null;
  update_available: boolean;
  changes: VersionChange[];
}

