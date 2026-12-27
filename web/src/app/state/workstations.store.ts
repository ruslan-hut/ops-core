import { Injectable, inject } from '@angular/core';
import { Observable } from 'rxjs';

import { ApiService } from '../core/api.service';

export type CleanupMode = 'DryRun' | 'Clean';
export type CleanupTrigger = 'Scheduled' | 'Startup' | 'Logoff' | 'Manual';

/** The script's triggers, in the order the page shows them. */
export const TRIGGERS: readonly CleanupTrigger[] = ['Scheduled', 'Startup', 'Logoff', 'Manual'];

/** One run of the cleanup script on a PC, as it reported it. */
export interface CleanupRun {
  runId: string;
  computer: string;
  user?: string;
  scope?: string;
  mode: CleanupMode;
  trigger: CleanupTrigger;
  startedAt: string;
  finishedAt: string;
  bootTime?: string;
  profiles: number;
  deleted: number;
  wouldDelete: number;
  errors: number;
  skipped: number;
  bytes: number;
  scriptVersion?: string;
  osVersion?: string;
  receivedAt: string;
}

export type FlagCode = 'silent' | 'missed_scheduled' | 'dry_run' | 'errors';

/** Something a PC is missing — computed by the server on every read. */
export interface WorkstationFlag {
  code: FlagCode;
  /** silent: working days without a run. */
  workdays?: number;
  /** missed_scheduled: local days, YYYY-MM-DD. */
  days?: string[];
  /** errors: how many the last run had. */
  errors?: number;
}

export interface WorkstationStatus {
  computer: string;
  active: boolean;
  expectedMode: CleanupMode;
  note?: string;
  firstSeenAt: string;
  updatedAt?: string;
  updatedBy?: string;
  lastRun?: CleanupRun;
  lastByTrigger: Partial<Record<CleanupTrigger, CleanupRun>>;
  lastReportAt?: string;
  runs30d: number;
  errors30d: number;
  flags: WorkstationFlag[];
}

export interface WorkstationsCheck {
  silentWorkdays: number;
  lastRunAt?: string;
  findings?: number;
}

export interface WorkstationPatch {
  active?: boolean;
  expectedMode?: CleanupMode;
  note?: string;
}

/** The security section's office PCs and their cleanup runs. Reads only —
 *  each screen keeps what it loaded; a change is an admin's and answers
 *  with the PC as it now is. */
@Injectable({ providedIn: 'root' })
export class WorkstationsStore {
  private readonly api = inject(ApiService);

  list(): Observable<{ workstations: WorkstationStatus[]; check: WorkstationsCheck; canEdit: boolean }> {
    return this.api.get('/security/workstations');
  }

  get(computer: string): Observable<{ workstation: WorkstationStatus; runs: CleanupRun[]; canEdit: boolean }> {
    return this.api.get(`/security/workstations/${encodeURIComponent(computer)}`);
  }

  patch(computer: string, body: WorkstationPatch): Observable<{ workstation: WorkstationStatus }> {
    return this.api.patch(`/security/workstations/${encodeURIComponent(computer)}`, body);
  }
}
