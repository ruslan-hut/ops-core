import { Injectable, inject, signal } from '@angular/core';
import { HttpClient } from '@angular/common/http';
import { TaskStatus } from '../shared/models';

/** Mirrors api/internal/tasks/stages/spec.go — the parsed stages.json. */
export interface StageAction {
  /** 'accept' / 'return' are the acceptance decision, not moves: no `to`. */
  kind: 'move' | 'tab' | 'accept' | 'return';
  to?: TaskStatus;
  tab?: 'overview' | 'activity' | 'unpack';
  /** With tab 'activity': which kind the feed's composer opens on. */
  composer?: 'comment' | 'checkin' | 'escalation';
  labelKey: string;
  gate: 'any' | 'progress' | 'manage' | 'start' | 'finalClose' | 'unpack' | 'accept' | 'returnToPrep' | 'recall';
  /** needsAcceptance / noAcceptance are evaluated with the viewer as the
   *  sender (tasks.ReleaseNeedsAcceptance). */
  when: '' | 'unpacked' | 'notUnpacked' | 'hasReviewer' | 'noReviewer' | 'needsAcceptance' | 'noAcceptance';
}

export interface StageDef {
  meaningKey: string;
  lines: Record<string, string>;
  actions: StageAction[];
}

export interface StagesSpec {
  version: string;
  stages: Record<TaskStatus, StageDef>;
}

/**
 * Loads the stage-guidance spec from assets/stages.json — the file is a
 * verbatim copy of the canonical api/internal/tasks/stages/stages.json
 * (CI compares the two byte-for-byte). Same posture as WikiStore: a
 * static asset fetched once, no API endpoint. The strip simply doesn't
 * render until the spec arrives — guidance is an enhancement, never a
 * blocker.
 */
@Injectable({ providedIn: 'root' })
export class StagesStore {
  private readonly http = inject(HttpClient);

  private readonly _spec = signal<StagesSpec | null>(null);
  readonly spec = this._spec.asReadonly();

  private requested = false;

  /** Idempotent — first caller triggers the fetch, the rest ride it. */
  load(): void {
    if (this.requested) return;
    this.requested = true;
    this.http.get<StagesSpec>('assets/stages.json').subscribe({
      next: (s) => this._spec.set(s),
      error: () => {
        // Missing/broken spec just means no guidance strip. Allow a
        // retry on next call rather than caching the failure forever.
        this.requested = false;
      },
    });
  }
}
