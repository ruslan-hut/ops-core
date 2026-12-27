import { Injectable, inject } from '@angular/core';
import { Observable, map } from 'rxjs';
import { ApiService } from '../core/api.service';
import { StoredFileService } from '../../ui/stored-file';
import { TimePeriod } from '../shared/time-period';

export interface TimeProjectLine {
  projectId?: string;
  name?: string;
  hidden?: boolean;
  minutes: number;
  entries: number;
  autoMinutes: number;
}

export interface TimeTaskLine {
  taskId?: string;
  title?: string;
  status?: string;
  projectId?: string;
  projectName?: string;
  hidden?: boolean;
  minutes: number;
  entries: number;
  autoMinutes: number;
  /** Entries worth a second look: cut to the cap, stopped at the end of the
   *  day, or a timer entry over 10 hours. */
  flagged?: number;
}

/** Why an entry is flagged (timereport.entryFlag). */
export type TimeEntryFlag = 'truncated' | 'autoStopped' | 'long';

export interface TimeRecord {
  id: string;
  date: string;
  taskId?: string;
  taskTitle?: string;
  projectId?: string;
  projectName?: string;
  hidden?: boolean;
  author: string;
  name: string;
  minutes: number;
  comment?: string;
  source: 'timer' | 'manual' | string;
  startedAt?: string;
  at: string;
  flag?: TimeEntryFlag;
  /** What the clock measured on a truncated entry. */
  measuredMinutes?: number;
}

export interface PersonTimeReport {
  period: TimePeriod;
  person: { email: string; name: string };
  project?: string;
  totalMinutes: number;
  entries: number;
  /** Time in progress counted from the status history, in working hours. */
  autoMinutes: number;
  flagged?: number;
  projects: TimeProjectLine[];
  tasks: TimeTaskLine[];
  records: TimeRecord[];
}

export interface TeamTimeLine {
  email: string;
  name: string;
  minutes: number;
  entries: number;
  autoMinutes: number;
  tasks: number;
  flagged?: number;
}

export interface TeamTimeReport {
  period: TimePeriod;
  totalMinutes: number;
  entries: number;
  autoMinutes: number;
  people: TeamTimeLine[];
}

export type TimeExportList = 'summary' | 'tasks' | 'entries';

export interface TimeExportQuery {
  scope: 'person' | 'team';
  list: TimeExportList;
  period: TimePeriod;
  person?: string | null;
  project?: string | null;
  lang: string;
}

/**
 * The time report (GET /time-report*). No state of its own: a report is the
 * answer for one person and period, and the screens hold it. The server
 * decides who may read whose — a 403 is the answer for anyone else.
 */
@Injectable({ providedIn: 'root' })
export class TimeReportStore {
  private readonly api = inject(ApiService);
  private readonly files = inject(StoredFileService);

  person(period: TimePeriod, person?: string | null, project?: string | null): Observable<PersonTimeReport> {
    return this.api.get<PersonTimeReport>('/time-report', {
      from: period.from, to: period.to, person: person ?? undefined, project: project ?? undefined,
    });
  }

  team(period: TimePeriod): Observable<TeamTimeReport> {
    return this.api.get<TeamTimeReport>('/time-report/team', { from: period.from, to: period.to });
  }

  /** Downloads one list as .xlsx under the name the server gives it. */
  export(q: TimeExportQuery): Observable<void> {
    return this.api.getFile('/time-report/export', {
      scope: q.scope, list: q.list, from: q.period.from, to: q.period.to,
      person: q.person ?? undefined, project: q.project ?? undefined, lang: q.lang,
    }).pipe(map(({ blob, name }) => this.files.saveBlob(blob, name ?? `time_${q.period.from}_${q.period.to}_${q.list}.xlsx`)));
  }
}
