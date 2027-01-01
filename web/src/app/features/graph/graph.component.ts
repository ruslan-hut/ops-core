import { ChangeDetectionStrategy, Component, DestroyRef, OnInit, computed, effect, inject, linkedSignal, signal, untracked, viewChild } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import { FormsModule } from '@angular/forms';
import { TranslateModule, TranslateService } from '@ngx-translate/core';
import { Subject, timer, switchMap, of, catchError, EMPTY } from 'rxjs';

import { GraphStore } from '../../state/graph.store';
import { SessionStore } from '../../state/session.store';
import { TranslationService } from '../../core/i18n/translation.service';
import { ApiService } from '../../core/api.service';
import { GRAPH_KINDS, GRAPH_KIND_META, GRAPH_MAP_BY, GraphEnvelope, GraphKind, GraphMapBy, LINK_CLASSES } from '../../shared/models';
import { bindQueryParams } from '../../core/list-query';

import { CardComponent } from '../../../ui/primitives/card.component';
import { ButtonComponent } from '../../../ui/primitives/button.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { PageComponent } from '../../../ui/primitives/page.component';
import { SearchBoxComponent } from '../../../ui/primitives/search-box.component';
import { ToolbarComponent } from '../../../ui/primitives/toolbar.component';
import { SegComponent, DsSegOption } from '../../../ui/primitives/seg.component';
import { DsSelectOption, SelectComponent } from '../../../ui/primitives/select.component';
import { ChipComponent } from '../../../ui/primitives/chip.component';
import { ToastService } from '../../../ui/primitives/toast.service';
import { FilterSheetComponent, FilterToggleComponent } from '../../../ui/primitives/filter-sheet.component';
import { FieldHelpDirective } from '../../../ui/primitives/field-help.directive';
import { HelpTipComponent } from '../../../ui/primitives/help-tip.component';
import { GraphDrawerComponent } from './graph-drawer.component';
import { GraphMapComponent, MapDetail, MapLinks } from './graph-map.component';
import { GraphFocusComponent } from './graph-focus.component';
import { GraphMinimapComponent } from './graph-minimap.component';
import { TrailStep, backTarget, rename, visit } from './graph-trail';
import { visibleNodes } from './graph-map.layout';
import { MapPath, shortestPath } from './graph-path';
import { dialogOpen } from '../../../ui/overlay';

type SearchRow = { key: string; graphId?: string; type: GraphKind; name: string; info: string };

const MAP_BY = new Set<string>(GRAPH_MAP_BY.map((b) => b.value));
const MAP_DETAIL = new Set<string>(['top', 'auto', 'all']);

/**
 * The knowledge-graph explorer. `/graph` is the map of the whole graph:
 * every node, grouped into clusters (processes, org structure, directions,
 * or none) that collapse into bubbles as you zoom out
 * (graph-map.component.ts). `/graph/:key` puts one node in focus — its
 * neighbours listed by kind on a lens over the map (graph-focus), the map
 * still mounted underneath, so going back lands where the reader was. The
 * corner keeps the trail of focused nodes (graph-minimap); a path between
 * two nodes is drawn on the map (graph-path). The drawer shows the card
 * and, for editors, the edits.
 */
@Component({
  selector: 'op-graph',
  host: {
    '(document:keydown.escape)': 'onEscape($event)',
    '(window:beforeunload)': 'beforeUnload($event)',
  },
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    TranslateModule, FormsModule, RouterLink,
    CardComponent, ButtonComponent, IconComponent, SegComponent, SelectComponent, ChipComponent,
    PageComponent, SearchBoxComponent, ToolbarComponent, FilterSheetComponent, FilterToggleComponent, FieldHelpDirective, HelpTipComponent,
    GraphDrawerComponent, GraphMapComponent, GraphFocusComponent, GraphMinimapComponent,
  ],
  template: `
    <ds-page [heading]="'graph.title' | translate" [fill]="true">
      @if (!routeKey()) {
        <ds-seg ngProjectAs="[ds-page-views]" [inline]="true" iconOnly="tablet" [options]="byOptions()" [value]="by()"
                [ariaLabel]="'graph.map.byLabel' | translate" (change)="setBy($event)" />
      }
      @if (session.isGraphEditor()) {
        <div ngProjectAs="[ds-page-actions]" class="gr__head-actions">
          <ds-button class="ds-hide-phone" variant="ghost" size="toolbar" (click)="exportGraph()" [loading]="exporting()"
                     [ariaLabel]="'graph.actions.export' | translate" [title]="'graph.actions.export' | translate">
            <ds-icon ds-button-leading name="download" [size]="18" />
            <span class="ds-label-desk">{{ 'graph.actions.export' | translate }}</span>
          </ds-button>
          <ds-button variant="secondary" size="toolbar" routerLink="/graph/import"
                     [ariaLabel]="'graph.actions.import' | translate" [title]="'graph.actions.import' | translate">
            <ds-icon ds-button-leading name="database_upload" [size]="18" />
            <span class="ds-label-desk">{{ 'graph.actions.import' | translate }}</span>
          </ds-button>
        </div>
      }

      <div class="gr__search">
        @if (pathFrom(); as pf) {
          <!-- Picking the other end of a path: the search (or a click on the map) answers it. -->
          <div class="gr__pathpick">
            <ds-icon name="route" [size]="18" />
            <span>{{ 'graph.path.pickEnd' | translate: { name: pathFromName() } }}</span>
            <ds-button variant="ghost" size="sm" (click)="cancelPath()">{{ 'common.cancel' | translate }}</ds-button>
          </div>
        }
        <ds-toolbar>
          <ds-search-box [value]="query()" (valueChange)="onQuery($event)" [placeholder]="'graph.searchPlaceholder' | translate" />
          @if (!noImport()) {
            <!-- The map's detail, or the focus's hops; the rest is in the sheet. -->
            <div ngProjectAs="[ds-toolbar-nav]" ds-toolbar-nav class="gr__map-tools">
              @if (routeKey()) {
                <ds-seg [inline]="true" [options]="hopOptions()" [value]="hops()" [ariaLabel]="'graph.focus.hopsLabel' | translate"
                        (change)="setHops($event)" />
              } @else {
                <ds-seg [inline]="true" [options]="detailOptions()" [value]="detail()"
                        [ariaLabel]="'graph.map.detailLabel' | translate" (change)="setDetail($event)" />
              }
              <ds-filter-toggle [sheet]="mapFilters" />
            </div>
          }
        </ds-toolbar>
        <ds-filter-sheet #mapFilters="dsFilterSheet" [heading]="'ds.filterSheet.heading' | translate"
                         [count]="mapFilterCount()" (reset)="resetMapFilters()">
          <div class="gr__sheet">
            <ds-select class="gr__type" [label]="'graph.typeFilter' | translate" [options]="typeOptions()"
                       [ngModel]="type()" (valueChange)="setType($event)" />
            @if (!routeKey()) {
              <div class="gr__sheet-group" [dsFieldHelp]="'fieldHelp.graph.mapLinks' | translate">
                <span class="ds-caption">{{ 'graph.map.links.label' | translate }}<ds-help-tip /></span>
                <ds-seg [inline]="true" [options]="linksOptions()" [value]="links()" [ariaLabel]="'graph.map.links.label' | translate"
                        (change)="links.set($event)" />
              </div>
              <div class="gr__sheet-group" [dsFieldHelp]="'fieldHelp.graph.mapKinds' | translate">
                <span class="ds-caption">{{ 'graph.map.kinds' | translate }}<ds-help-tip /></span>
                <div class="gr__kinds">
                  @for (k of mapKinds(); track k) {
                    <label class="gr__check">
                      <input type="checkbox" [checked]="!hiddenKinds().has(k)" (change)="toggleKind(k)" />
                      <i class="gr__swatch" [class]="'gr__swatch gr__swatch--' + k"></i>{{ kindLabel(k) | translate }}
                    </label>
                  }
                </div>
              </div>
            }
            <div class="gr__sheet-group" [dsFieldHelp]="'fieldHelp.graph.mapClasses' | translate">
              <span class="ds-caption">{{ 'graph.map.classes' | translate }}<ds-help-tip /></span>
              <div class="gr__classes">
                @for (c of classFilters; track c.value) {
                  <button type="button" class="gr__class" [class.gr__class--on]="classOn(c.value)" (click)="toggleClass(c.value)"
                          [attr.aria-pressed]="classOn(c.value)">
                    <ds-chip variant="status" [token]="c.token" size="sm">{{ c.labelKey | translate }}</ds-chip>
                  </button>
                }
              </div>
            </div>
            @if (!routeKey()) {
              <label class="gr__check" [dsFieldHelp]="'fieldHelp.graph.mapDefects' | translate">
                <input type="checkbox" [checked]="defects()" (change)="defects.set(!defects())" />
                <span>{{ 'graph.map.defects' | translate }}<ds-help-tip /></span>
              </label>
              <label class="gr__check" [dsFieldHelp]="'fieldHelp.graph.mapHideUnassigned' | translate">
                <input type="checkbox" [checked]="hideUnassigned()" (change)="hideUnassigned.set(!hideUnassigned())" />
                <span>{{ 'graph.map.hideUnassigned' | translate }}<ds-help-tip /></span>
              </label>
            }
          </div>
        </ds-filter-sheet>
        @if (searchState() === 'loading') {
          <p class="gr__results gr__hint" role="status">{{ 'common.loading' | translate }}</p>
        } @else if (searchState() === 'failed') {
          <div class="gr__results gr__hint" role="alert">
            {{ 'graph.searchFailed' | translate }}
            <ds-button size="sm" variant="secondary" (click)="search()">{{ 'common.retry' | translate }}</ds-button>
          </div>
        }
        @if (results(); as rs) {
          @if (rs.length > 0) {
            <ul class="gr__results" role="listbox">
              @for (r of rs; track r.key) {
                <li>
                  <button type="button" class="gr__result" (click)="pickResult(r.key)" role="option">
                    <ds-icon [name]="kindIcon(r.type)" [size]="18" />
                    <span class="gr__result-name">{{ r.name }}</span>
                    <span class="gr__result-info">{{ r.info }}</span>
                    @if (r.graphId) { <code class="gr__gid">{{ r.graphId }}</code> }
                  </button>
                </li>
              }
            </ul>
          } @else if (searchState() === 'ambiguous') {
            <p class="gr__results gr__hint">{{ 'graph.searchAmbiguous' | translate: { n: searchTotal() } }}</p>
          } @else if (searchState() === 'empty') {
            <p class="gr__results gr__hint">{{ 'graph.noResults' | translate }}</p>
          }
        }
      </div>

      @if (noImport()) {
        <ds-card padding="lg">
          <div class="gr__empty">
            <ds-icon name="hub" [size]="32" />
            <span>{{ 'graph.overview.noImport' | translate }}</span>
            @if (session.isGraphEditor()) {
              <ds-button variant="primary" size="sm" routerLink="/graph/import">{{ 'graph.actions.import' | translate }}</ds-button>
            }
          </div>
        </ds-card>
      } @else {
        <section class="gr__explore">
          <!-- The map is always mounted; a focused node is a lens over it, so
               leaving focus lands exactly where the reader was. -->
          <div class="gr__canvas-wrap gr__canvas-wrap--map">
            @if (store.mapError(); as err) {
              <ds-card padding="lg">
                <div class="gr__empty">
                  <ds-icon name="error" [size]="32" />
                  <span>{{ ('graph.map.error.' + err) | translate }}</span>
                  <ds-button variant="secondary" size="sm" (click)="store.loadMap(by(), defects())">{{ 'common.retry' | translate }}</ds-button>
                  @if (by() !== 'process') {
                    <ds-button variant="secondary" size="sm" (click)="setBy('process')">{{ 'graph.map.by.process' | translate }}</ds-button>
                  }
                </div>
              </ds-card>
            } @else {
              @if (store.mapLoading() && !store.map()) {
                <div class="gr__loading">{{ 'common.loading' | translate }}</div>
              }
              <op-graph-map [map]="store.map()" [detail]="detail()" [hiddenKinds]="hiddenKinds()"
                            [hiddenClasses]="hiddenClasses()" [hideUnassigned]="hideUnassigned()"
                            [selected]="mapSelected()" [links]="links()" [path]="path()?.nodes ?? null"
                            (pick)="onMapPick($event)" />
              @if (!routeKey()) {
                @if (path(); as p) {
                  <div class="gr__pick gr__path" role="region" [attr.aria-label]="'graph.path.title' | translate">
                    <div class="gr__path-head">
                      <span class="ds-caption">{{ 'graph.path.steps' | translate: { n: p.nodes.length - 1 } }}</span>
                      <button type="button" class="gr__pick-close" (click)="clearPath()" [attr.aria-label]="'graph.path.clear' | translate">
                        <ds-icon name="close" [size]="18" />
                      </button>
                    </div>
                    <ol class="gr__path-list">
                      @for (st of pathSteps(); track st.key; let last = $last) {
                        <li>
                          <button type="button" class="gr__path-step" (click)="open(st.key)" [title]="st.name">
                            <ds-icon [name]="kindIcon(st.kind)" [size]="16" /><span>{{ st.name }}</span>
                          </button>
                          @if (!last) { <ds-icon class="gr__path-sep" name="arrow_forward" [size]="14" /> }
                        </li>
                      }
                    </ol>
                  </div>
                } @else {
                  @if (selectedNode(); as sn) {
                  <div class="gr__pick">
                    <div class="gr__pick-name">
                      <ds-icon [name]="kindIcon(sn.kind)" [size]="18" />
                      <span>{{ sn.name }}</span>
                    </div>
                    @if (store.error(); as err) {
                      <span role="alert">{{ ('graph.error.' + err) | translate }}</span>
                    }
                    <div class="gr__pick-actions">
                      <ds-button variant="primary" size="sm" (click)="open(sn.key)">
                        <ds-icon ds-button-leading name="hub" [size]="18" />{{ 'graph.map.neighborhood' | translate }}
                      </ds-button>
                      <ds-button variant="secondary" size="sm" [loading]="store.loading()" (click)="openCard(sn.key)">
                        <ds-icon ds-button-leading name="info" [size]="18" />{{ 'graph.map.card' | translate }}
                      </ds-button>
                      <ds-button variant="ghost" size="sm" (click)="startPath(sn.key, sn.name)" [title]="'graph.path.start' | translate">
                        <ds-icon ds-button-leading name="route" [size]="18" /><span class="ds-label-wide">{{ 'graph.path.start' | translate }}</span>
                      </ds-button>
                      <button type="button" class="gr__pick-close" (click)="selectOnMap('')" [attr.aria-label]="'graph.map.clear' | translate">
                        <ds-icon name="close" [size]="18" />
                      </button>
                    </div>
                  </div>
                  }
                }
              } @else {
                <op-graph-focus [neighborhood]="store.neighborhood()" [loading]="store.loading()" [backLabel]="backLabel()"
                                (pick)="open($event)" (card)="drawerOpen.set(true)" (back)="goBack()">
                  <ds-button variant="secondary" size="sm" (click)="drawerOpen.set(true)" [title]="'graph.actions.card' | translate">
                    <ds-icon ds-button-leading name="info" [size]="18" /><span class="ds-label-wide">{{ 'graph.actions.card' | translate }}</span>
                  </ds-button>
                  <ds-button variant="ghost" size="sm" (click)="showOnMap()" [title]="'graph.focus.showOnMap' | translate">
                    <ds-icon ds-button-leading name="my_location" [size]="18" /><span class="ds-label-wide">{{ 'graph.focus.showOnMap' | translate }}</span>
                  </ds-button>
                  <ds-button variant="ghost" size="sm" (click)="startPath(routeKey(), focusName())" [title]="'graph.path.start' | translate">
                    <ds-icon ds-button-leading name="route" [size]="18" /><span class="ds-label-wide">{{ 'graph.path.start' | translate }}</span>
                  </ds-button>
                </op-graph-focus>
                @if (store.error(); as err) {
                  <div class="gr__focus-error">
                    <ds-card padding="lg">
                      <div class="gr__empty">
                        <ds-icon name="error" [size]="32" />
                        <span>{{ ('graph.error.' + err) | translate }}</span>
                        <ds-button variant="secondary" size="sm" (click)="store.reloadNode()">{{ 'common.retry' | translate }}</ds-button>
                        <ds-button variant="secondary" size="sm" (click)="goBack()">{{ 'common.back' | translate }}</ds-button>
                      </div>
                    </ds-card>
                  </div>
                }
              }
              <op-graph-minimap [map]="store.map()" [layout]="mapView()?.layoutSig() ?? null" [view]="mapView()?.view() ?? null"
                                [trail]="trail()" [mapLabel]="mapHere()" (pan)="panMap($event)" (jump)="jumpTo($event)" />
            }
          </div>
          <div class="gr__foot">
            @if (store.map(); as m) {
              <span class="ds-caption ds-tabular">{{ 'graph.map.stats' | translate: { nodes: m.nodes.length, edges: m.edges.length } }}</span>
            }
            @for (tile of overviewTiles(); track tile.key) {
              <span class="ds-caption"><b class="ds-tabular">{{ tile.value }}</b> {{ tile.labelKey | translate }}</span>
            }
            @if (store.overview()?.meta?.['built']; as built) {
              <span class="ds-caption gr__passport">{{ 'graph.overview.passport' | translate: { built: built, v: store.overview()?.meta?.['version'] ?? '' } }}</span>
            }
          </div>
          <div class="gr__legend">
            @for (k of (routeKey() ? kinds : mapKinds()); track k) {
              <span class="gr__legend-item"><i class="gr__swatch" [class]="'gr__swatch gr__swatch--' + k"></i>{{ kindLabel(k) | translate }}</span>
            }
          </div>
        </section>
      }

      @if (drawerOpen() && store.card(); as card) {
        <op-graph-drawer [card]="card" [kind]="store.node()!.kind" [nodeKey]="store.neighborhood()!.center"
                         [neighborhood]="store.neighborhood()" [editor]="session.isGraphEditor()"
                         (close)="closeDrawer()" (navigate)="open($event)" />
      }
    </ds-page>
  `,
  styles: [`
    :host { display: block; min-height: 100%; }
    @media (min-width: 768px) { :host { display: flex; flex-direction: column; } ds-page { flex: 1 1 auto; } }
    op-graph-drawer { display: contents; }
    .gr__head-actions { display: flex; gap: .5rem; }
    .gr__search { position: relative; display: flex; flex-direction: column; gap: .75rem; }
    /* Over the map: a list in the flow would squeeze the canvas on every key. */
    .gr__results { position: absolute; z-index: 5; top: calc(100% + .25rem); left: 0; width: min(36rem, 100%); max-height: min(28rem, 60dvh); overflow: auto;
                   list-style: none; margin: 0; padding: .375rem; display: flex; flex-direction: column; gap: .125rem;
                   border-radius: var(--radius-md, 8px); background: var(--surface-raised); box-shadow: var(--shadow-3); }
    .gr__result { width: 100%; display: grid; grid-template-columns: auto 1fr; gap: .15rem .5rem; align-items: center; text-align: left;
                  padding: .5rem .6rem; border-radius: var(--radius-sm, 4px); border: 1px solid transparent; background: var(--surface-raised);
                  color: var(--text-primary); cursor: pointer; font: inherit; }
    .gr__result:hover, .gr__result:focus-visible { border-color: var(--accent); outline: none; }
    .gr__result ds-icon { grid-row: span 2; color: var(--text-muted); }
    .gr__result-name { font-weight: 500; }
    /* A shared subprocess lists every parent; two lines is enough to tell
       candidates apart, the card has the rest. */
    .gr__result-info { color: var(--text-muted); font-size: .8rem; display: -webkit-box; -webkit-line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; }
    .gr__gid { grid-column: 2; font-size: .75rem; color: var(--text-muted); }
    .gr__hint { padding: .75rem 1rem; color: var(--text-muted); font-size: .875rem; }
    .gr__passport { color: var(--text-muted); font-size: .8rem; }
    .gr__empty { display: flex; flex-direction: column; align-items: center; gap: .75rem; color: var(--text-muted); text-align: center; }
    .gr__explore { flex: 1 1 auto; display: flex; flex-direction: column; gap: .5rem; min-height: 0; padding-bottom: 1rem; }
    .gr__classes { display: flex; flex-wrap: wrap; gap: .25rem; }
    .gr__class { min-height: 32px; border: 0; background: none; padding: 0; cursor: pointer; opacity: .45; }
    .gr__class--on { opacity: 1; }
    .gr__canvas-wrap { position: relative; }
    /* The map is the screen: it takes what the header and toolbar leave. */
    .gr__canvas-wrap--map { height: calc(100dvh - 17rem); min-height: 380px; }
    .gr__canvas-wrap--map > op-graph-map { position: absolute; inset: 0; }
    .gr__map-tools { display: flex; align-items: center; justify-content: space-between; gap: .5rem; }
    .gr__sheet { display: flex; flex-direction: column; gap: .75rem; }
    .gr__sheet-group { display: flex; flex-direction: column; gap: .35rem; }
    .gr__kinds { display: flex; flex-wrap: wrap; gap: .25rem .9rem; }
    .gr__check { display: inline-flex; align-items: center; gap: .4rem; min-height: 32px; cursor: pointer; font-size: .875rem; color: var(--text-primary); }
    .gr__pick { position: absolute; left: .5rem; right: .5rem; bottom: .5rem; z-index: 2; display: flex; flex-wrap: wrap; align-items: center;
                justify-content: space-between; gap: .5rem; padding: .5rem .75rem; border-radius: var(--radius-md, 8px);
                background: var(--surface-raised); box-shadow: var(--shadow-2); }
    .gr__pick-name { display: flex; align-items: center; gap: .4rem; min-width: 0; font-weight: 500; }
    .gr__pick-name span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
    .gr__pick-name ds-icon { color: var(--text-muted); flex: none; }
    .gr__pick-actions { display: flex; flex-wrap: wrap; max-width: 100%; align-items: center; gap: .35rem; }
    .gr__pick-close { display: grid; place-items: center; width: 2.5rem; height: 2.5rem; border: 0; border-radius: var(--radius-sm, 4px);
                      background: none; color: var(--text-muted); cursor: pointer; }
    .gr__pick-close:hover { color: var(--text-primary); background: var(--surface-sunken); }
    .gr__foot { display: flex; flex-wrap: wrap; gap: .25rem 1rem; color: var(--text-secondary); }
    .gr__loading { position: absolute; inset: 0; display: grid; place-items: center; color: var(--text-muted); z-index: 1; }
    .gr__legend { display: flex; flex-wrap: wrap; gap: .25rem .9rem; font-size: .78rem; color: var(--text-secondary); }
    .gr__legend-item { display: inline-flex; align-items: center; gap: .35rem; }
    .gr__swatch { width: .7rem; height: .7rem; border-radius: 50%; display: inline-block; }
    .gr__swatch--process { background: var(--graph-node-process); }
    .gr__swatch--subprocess { background: var(--graph-node-subprocess); }
    .gr__swatch--task { background: var(--graph-node-task); }
    .gr__swatch--position { background: var(--graph-node-position); }
    .gr__swatch--employee { background: var(--graph-node-employee); }
    .gr__swatch--document { background: var(--graph-node-document); }
    .gr__swatch--concept { background: var(--graph-node-concept); }
    .gr__swatch--direction { background: var(--graph-node-direction); }
    .gr__swatch--defect { background: var(--graph-node-defect); }
    .gr__pathpick { display: flex; align-items: center; gap: .5rem; color: var(--text-primary); font-size: .875rem; }
    .gr__pathpick ds-icon { color: var(--accent); }
    .gr__pathpick span { flex: 1; min-width: 0; }
    .gr__path { flex-direction: column; align-items: stretch; gap: .25rem; }
    .gr__path-head { display: flex; align-items: center; justify-content: space-between; }
    .gr__path-head .ds-caption { color: var(--text-muted); }
    .gr__path-list { list-style: none; margin: 0; padding: 0; display: flex; flex-wrap: wrap; align-items: center; gap: .25rem; max-height: 9rem; overflow: auto; }
    .gr__path-list li { display: inline-flex; align-items: center; gap: .25rem; min-width: 0; }
    .gr__path-step { display: inline-flex; align-items: center; gap: .3rem; max-width: 16rem; min-height: 32px; padding: 0 .5rem; border: 0;
                     border-radius: var(--radius-sm, 4px); background: var(--surface-sunken); color: var(--text-primary); font: inherit; font-size: .8rem; cursor: pointer; }
    .gr__path-step span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
    .gr__path-step ds-icon { color: var(--text-muted); flex: none; }
    .gr__path-step:hover { color: var(--accent); }
    .gr__path-sep { color: var(--text-muted); }
    /* The selection bar leaves the corner to the trail toggle on a phone. */
    .gr__pick { right: 3.5rem; }
    @media (max-width: 767.98px) {
      :host { --seg-height: 32px; }
      .gr__pick:not(.gr__path) { padding-right: .5rem; }
      .gr__pick-name { width: 100%; padding-right: 2.5rem; min-height: 40px; }
      .gr__pick:not(.gr__path) .gr__pick-close { position: absolute; top: .5rem; right: .5rem; }
    }
    .gr__focus-error { position: absolute; inset: 0; z-index: 4; display: grid; place-items: center; padding: 1rem; }
    @media (min-width: 768px) {
      .gr__sheet { flex-direction: row; flex-wrap: wrap; align-items: flex-start; gap: .75rem 2rem; }
      .gr__type { width: 14rem; }
      .gr__map-tools { flex: none; }
      .gr__canvas-wrap--map { flex: 1 1 auto; height: auto; min-height: 420px; }
      .gr__pick { right: auto; max-width: min(36rem, calc(100% - 15rem)); }
    }
  `],
})
export class GraphComponent implements OnInit {
  protected readonly store = inject(GraphStore);
  protected readonly session = inject(SessionStore);
  protected readonly router = inject(Router);
  private readonly route = inject(ActivatedRoute);
  private readonly translate = inject(TranslateService);
  private readonly i18n = inject(TranslationService);
  private readonly api = inject(ApiService);
  private readonly toast = inject(ToastService);
  private readonly destroyRef = inject(DestroyRef);

  protected readonly kinds = GRAPH_KINDS;
  protected readonly classFilters = LINK_CLASSES.filter((c) => c.value !== 'unconfirmed');
  protected readonly query = signal('');
  protected readonly type = signal<string>('');
  protected readonly results = signal<SearchRow[] | null>(null);
  protected readonly searchState = signal<'idle' | 'loading' | 'failed' | 'empty' | 'ambiguous' | 'ok'>('idle');
  protected readonly searchTotal = signal(0);
  protected readonly hops = signal('1');
  protected readonly classes = signal<Set<string>>(new Set(['describes', 'describes_media', 'tool', 'concerns', 'wrong']));
  protected readonly drawerOpen = signal(false);
  protected readonly exporting = signal(false);

  // --- the map (/graph) ------------------------------------------------
  /** The route's node key: empty on the map, set while a node is in focus. */
  protected readonly routeKey = signal('');
  protected readonly by = signal<GraphMapBy>('process');
  protected readonly detail = signal<MapDetail>('auto');
  protected readonly links = signal<MapLinks>('hover');
  protected readonly hiddenKinds = signal<ReadonlySet<string>>(new Set());
  protected readonly defects = signal(false);
  protected readonly hideUnassigned = signal(false);
  protected readonly mapSelected = signal('');
  protected readonly mapView = viewChild(GraphMapComponent);

  // --- the trail and the path --------------------------------------------
  /** Nodes focused, in order (graph-trail.ts); empty on the map. */
  protected readonly trail = signal<TrailStep[]>([]);
  /** Set while the reader picks the other end of a path. */
  protected readonly pathFrom = signal('');
  protected readonly pathFromName = signal('');
  protected readonly path = linkedSignal<MapPath | null>(() => {
    this.store.map();
    this.classes();
    this.hiddenKinds();
    this.hideUnassigned();
    return null;
  });
  private readonly drawer = viewChild(GraphDrawerComponent);
  /** When the drawer last closed itself on Esc, so the same key doesn't also leave focus. */
  private drawerClosedAt = 0;

  /** The edge classes the chips switch off, for the map (the focus sends
   *  the ones switched on to the server instead). */
  protected readonly hiddenClasses = computed<ReadonlySet<string>>(() => {
    const on = this.classes();
    return new Set(this.classFilters.map((c) => c.value as string).filter((c) => !on.has(c)));
  });

  /** Kinds present in the map (defects only when asked for). */
  protected readonly mapKinds = computed<GraphKind[]>(() => {
    const m = this.store.map();
    if (!m) return GRAPH_KINDS.filter((k) => k !== 'defect');
    const seen = new Set<string>(m.nodes.map((n) => n.kind));
    return GRAPH_KINDS.filter((k) => seen.has(k) || this.hiddenKinds().has(k));
  });

  protected readonly selectedNode = computed(() => {
    const key = this.mapSelected();
    return key ? this.store.map()?.nodes.find((n) => n.key === key) ?? null : null;
  });

  protected readonly mapFilterCount = computed(() => (this.type() ? 1 : 0) + (this.routeKey()
    ? this.hiddenClasses().size
    : this.hiddenKinds().size + this.hiddenClasses().size + (this.defects() ? 1 : 0) + (this.hideUnassigned() ? 1 : 0)
      + (this.links() === 'all' ? 1 : 0)));

  /** Nothing has ever been imported: the map would be empty. */
  protected readonly noImport = computed(() => {
    const ov = this.store.overview();
    const m = this.store.map();
    return !!ov && !ov.error && !ov.meta?.['built'] && !!m && m.nodes.length === 0 && !this.store.mapError();
  });

  /** The focused node's name, once loaded. */
  protected readonly focusName = computed(() => {
    const nb = this.store.neighborhood();
    return nb?.nodes.find((n) => n.key === nb.center)?.name ?? '';
  });

  /** What "back" from the focus lands on: the previous node, or the map (''). */
  protected readonly backLabel = computed(() => {
    const t = this.trail();
    const prev = backTarget(t);
    return prev ? t[t.length - 2].name || prev : '';
  });

  /** The cluster the map is zoomed into, naming the trail's map row. */
  protected readonly mapHere = computed(() => {
    const c = this.mapView()?.crumbs() ?? [];
    return c.length ? c[c.length - 1].name : '';
  });

  protected readonly pathSteps = computed(() => {
    const p = this.path();
    const m = this.store.map();
    if (!p || !m) return [];
    return p.nodes.map((i) => m.nodes[i]);
  });

  protected readonly byOptions = computed<DsSegOption<GraphMapBy>[]>(() => {
    this.i18n.lang();
    return GRAPH_MAP_BY.map((b) => ({ value: b.value, label: this.translate.instant(b.labelKey), icon: b.icon }));
  });

  protected readonly detailOptions = computed<DsSegOption<MapDetail>[]>(() => {
    this.i18n.lang();
    return (['top', 'auto', 'all'] as const).map((d) => ({ value: d, label: this.translate.instant('graph.map.detail.' + d) }));
  });

  protected readonly linksOptions = computed<DsSegOption<MapLinks>[]>(() => {
    this.i18n.lang();
    return (['hover', 'all'] as const).map((v) => ({ value: v, label: this.translate.instant('graph.map.links.' + v) }));
  });

  private readonly query$ = new Subject<{ q: string; type: string } | null>();
  // The neighborhood API treats an empty list as unrestricted. A nonmatching
  // class excludes classified edges while retaining structural neighbors.
  private readonly classParam = computed(() => Array.from(this.classes()).join(',') || 'none');

  protected readonly typeOptions = computed<DsSelectOption[]>(() => {
    this.i18n.lang();
    return [
      { value: '', label: this.translate.instant('common.all') },
      ...GRAPH_KINDS.filter((k) => k !== 'defect').map((k) => ({
        value: k, label: this.translate.instant(GRAPH_KIND_META[k].labelKey),
      })),
    ];
  });

  protected readonly hopOptions = computed<DsSegOption[]>(() => {
    this.i18n.lang();
    return [
      { value: '1', label: this.translate.instant('graph.hops.one') },
      { value: '2', label: this.translate.instant('graph.hops.two') },
    ];
  });

  protected readonly overviewTiles = computed(() => {
    const ov = this.store.overview();
    if (!ov?.numbers) return [];
    const keys = ['tasks', 'processes', 'subprocesses', 'positions', 'documents', 'tasksNoDoc', 'tasksNoCover', 'concepts', 'conceptOrphans', 'defects', 'links', 'links_wrong'];
    return keys.filter((k) => ov.numbers![k] !== undefined).map((k) => ({ key: k, value: ov.numbers![k], labelKey: 'graph.num.' + k }));
  });

  constructor() {
    this.destroyRef.onDestroy(() => this.store.leaveExplorer());
    this.query$.pipe(
      switchMap(request => request ? timer(250).pipe(
        switchMap(() => this.store.search(request.q, request.type || undefined)),
        catchError(() => of(null)),
      ) : EMPTY),
      takeUntilDestroyed(this.destroyRef),
    ).subscribe(e => this.applySearch(e));
    // The map's grouping, detail, links and hidden kinds live in the URL, so
    // a view of the map can be shared.
    bindQueryParams([
      { key: 'by', get: () => this.by(), set: (v) => { if (MAP_BY.has(v)) this.by.set(v as GraphMapBy); } },
      { key: 'detail', get: () => this.detail(), set: (v) => { if (MAP_DETAIL.has(v)) this.detail.set(v as MapDetail); } },
      { key: 'links', get: () => this.links(), set: (v) => { if (v === 'hover' || v === 'all') this.links.set(v); } },
      {
        key: 'hide',
        get: () => Array.from(this.hiddenKinds()).sort().join(','),
        set: (v) => this.hiddenKinds.set(new Set(v.split(',').filter((k) => (GRAPH_KINDS as readonly string[]).includes(k)))),
      },
    ]);
    // The map is always under the focus lens, so it loads on either URL;
    // a grouping seen before switches back at once from the cache.
    effect(() => {
      const by = this.by();
      const defects = this.defects();
      untracked(() => this.store.loadMap(by, defects));
    });
    // One read per route or filter change. A map card is requested explicitly.
    effect(() => {
      const key = this.routeKey();
      const hops = Number(this.hops());
      const classes = this.classParam();
      if (key) untracked(() => this.store.loadNode(key, { hops, classes }).subscribe({ error: () => {} }));
    });
    // A step's name and kind fill in once its node has loaded.
    effect(() => {
      const r = this.store.node();
      const nb = r?.neighborhood;
      const c = nb?.nodes.find((n) => n.key === nb.center);
      if (c) untracked(() => this.trail.update((t) => rename(t, c.key, c.name, c.kind)));
    });
  }

  ngOnInit(): void {
    this.store.loadOverview().subscribe({ error: () => {} });
    this.route.paramMap.pipe(takeUntilDestroyed(this.destroyRef)).subscribe((pm) => {
      const key = pm.get('key') ?? '';
      const left = this.routeKey();
      if (key && key !== this.store.nodeKey()) this.store.clearNode();
      this.routeKey.set(key);
      this.clearSearch();
      this.drawerOpen.set(false);
      if (key) {
        // Every arrival reconciles the trail — a click, Back, a deep link.
        const known = this.store.map()?.nodes.find((n) => n.key === key);
        this.trail.update((t) => visit(t, { key, name: known?.name ?? '', kind: known?.kind }));
        this.selectOnMap('');
      } else {
        this.trail.set([]);
        this.store.clearNode();
        // Back on the map: the node just left stays marked where it sits.
        if (left && this.store.map()?.nodes.some((n) => n.key === left)) this.selectOnMap(left);
      }
    });
  }

  canLeave(): boolean | Promise<boolean> {
    return this.drawer()?.canLeave() ?? true;
  }

  beforeUnload(event: BeforeUnloadEvent): void {
    this.drawer()?.beforeUnload(event);
  }

  protected onEscape(ev: KeyboardEvent): void {
    // The drawer and any dialog own Esc while they are up.
    if (ev.defaultPrevented || dialogOpen() || this.drawer() || performance.now() - this.drawerClosedAt < 100) return;
    const t = ev.target as HTMLElement | null;
    if (t && (t.tagName === 'INPUT' || t.tagName === 'TEXTAREA' || t.isContentEditable)) return;
    if (this.searchState() !== 'idle') {
      this.clearSearch();
    } else if (this.pathFrom()) {
      this.cancelPath();
    } else if (this.routeKey()) {
      this.goBack();
    } else if (this.path()) {
      this.clearPath();
    } else if (this.mapSelected()) {
      this.selectOnMap('');
    }
  }

  protected closeDrawer(): void {
    this.drawerOpen.set(false);
    if (!this.routeKey()) this.store.clearNode();
    this.drawerClosedAt = performance.now();
  }

  protected onQuery(q: string): void {
    this.query.set(q);
    this.search();
  }

  protected setType(t: string): void {
    this.type.set(t);
    this.search();
  }

  protected search(): void {
    const q = this.query().trim();
    this.results.set(null);
    this.searchState.set(q.length < 2 ? 'idle' : 'loading');
    this.query$.next(q.length < 2 ? null : { q, type: this.type() });
  }

  private applySearch(e: GraphEnvelope | null): void {
    if (!e) {
      this.results.set(null);
      this.searchState.set('failed');
      return;
    }
    const rows = (e.list ?? []) as unknown as SearchRow[];
    this.searchTotal.set(e.completeness?.total ?? rows.length);
    if (e.error === 'E-AMBIGUOUS') {
      this.results.set(rows);
      this.searchState.set('ambiguous');
    } else if (rows.length === 0) {
      this.results.set([]);
      this.searchState.set('empty');
    } else {
      this.results.set(rows);
      this.searchState.set('ok');
    }
  }

  private clearSearch(): void {
    this.query$.next(null);
    this.results.set(null);
    this.searchState.set('idle');
  }

  /** Focuses a node: one navigation, so the trail and browser Back agree. */
  protected open(key: string): void {
    this.clearSearch();
    this.router.navigate(['/graph', key], { queryParamsHandling: 'preserve' });
  }

  /** Back one step: the previous node, or the map from the first. */
  protected goBack(): void {
    const prev = backTarget(this.trail());
    if (prev) this.open(prev);
    else this.router.navigate(['/graph'], { queryParamsHandling: 'preserve' });
  }

  /** A trail row: -1 is the map, anything else a step to cut back to. */
  protected jumpTo(i: number): void {
    const step = i >= 0 ? this.trail()[i] : undefined;
    if (step) this.open(step.key);
    else if (this.routeKey()) this.router.navigate(['/graph'], { queryParamsHandling: 'preserve' });
  }

  protected panMap(p: { x: number; y: number }): void {
    this.mapView()?.centerOn(p.x, p.y);
  }

  /** Leaves the focus and flies the map to the node. */
  protected showOnMap(): void {
    const key = this.routeKey();
    this.router.navigate(['/graph'], { queryParamsHandling: 'preserve' }).then(() => this.flyTo(key));
  }

  private flyTo(key: string): void {
    const node = this.store.map()?.nodes.find((n) => n.key === key);
    if (!node) {
      this.toast.show(this.translate.instant('graph.focus.notOnMap'));
      return;
    }
    if (this.hiddenKinds().has(node.kind)) this.toggleKind(node.kind);
    this.selectOnMap(key);
    // After a filter change the layout rebuilds on the next frame.
    requestAnimationFrame(() => this.mapView()?.focusNode(key));
  }

  /** A search hit: the other end of a path being picked; in focus, the node
   *  to focus next; on the map, fly to it — a node the map does not hold (a
   *  hidden kind, a defect) is focused instead. */
  protected pickResult(key: string): void {
    if (this.pathFrom()) {
      this.clearSearch();
      this.finishPath(key);
      return;
    }
    const node = this.store.map()?.nodes.find((n) => n.key === key);
    if (this.routeKey() || !this.mapView() || !node || this.hiddenKinds().has(node.kind)) {
      this.open(key);
      return;
    }
    this.clearSearch();
    this.selectOnMap(key);
    this.mapView()!.focusNode(key);
  }

  protected selectOnMap(key: string): void {
    if (!this.routeKey() && this.store.nodeKey() !== key && !this.drawer()) {
      this.drawerOpen.set(false);
      this.store.clearNode();
    }
    this.mapSelected.set(key);
  }

  protected onMapPick(key: string): void {
    if (this.pathFrom() && key) {
      this.finishPath(key);
      return;
    }
    this.selectOnMap(key);
  }

  /** The card of a node picked on the map, without leaving the map. */
  protected openCard(key: string): void {
    if (key !== this.mapSelected() || this.routeKey()) return;
    this.drawerOpen.set(true);
    this.store.loadNode(key, { hops: Number(this.hops()), classes: this.classParam() }).subscribe({ error: () => {} });
  }

  // --- path A → B ----------------------------------------------------------

  protected startPath(key: string, name: string): void {
    if (!this.routeKey() && !this.drawer()) {
      this.drawerOpen.set(false);
      this.store.clearNode();
    }
    this.pathFrom.set(key);
    this.pathFromName.set(name);
    this.path.set(null);
  }

  protected cancelPath(): void {
    this.pathFrom.set('');
    this.pathFromName.set('');
  }

  protected clearPath(): void {
    this.path.set(null);
  }

  private finishPath(to: string): void {
    const from = this.pathFrom();
    this.cancelPath();
    const m = this.store.map();
    if (!m) return;
    const index = (k: string): number => m.nodes.findIndex((n) => n.key === k);
    const a = index(from);
    const b = index(to);
    if (a < 0 || b < 0) {
      this.toast.warning(this.translate.instant('graph.path.notOnMap'));
      return;
    }
    const p = shortestPath(m, a, b, this.hiddenClasses());
    if (!p) {
      this.toast.warning(this.translate.instant('graph.path.none'));
      return;
    }
    // Every node of the path must be drawable.
    const hidden = new Set(p.nodes.map((i) => m.nodes[i].kind).filter((k) => this.hiddenKinds().has(k)));
    if (hidden.size) {
      const next = new Set(this.hiddenKinds());
      hidden.forEach((k) => next.delete(k));
      this.hiddenKinds.set(next);
    }
    if (this.hideUnassigned()) {
      const visible = visibleNodes(m, { hiddenKinds: this.hiddenKinds(), hideUnassigned: true });
      if (p.nodes.some(i => !visible[i])) this.hideUnassigned.set(false);
    }
    const show = (): void => {
      if (m !== this.store.map()) return;
      this.path.set(p);
      this.selectOnMap('');
      requestAnimationFrame(() => this.mapView()?.showNodes(p.nodes));
    };
    if (this.routeKey()) this.router.navigate(['/graph'], { queryParamsHandling: 'preserve' }).then(ok => { if (ok) show(); });
    else show();
  }

  protected setBy(b: GraphMapBy): void {
    this.selectOnMap('');
    this.by.set(b);
  }

  protected setDetail(d: MapDetail): void { this.detail.set(d); }

  protected toggleKind(k: string): void {
    const next = new Set(this.hiddenKinds());
    if (next.has(k)) next.delete(k); else next.add(k);
    this.hiddenKinds.set(next);
  }

  protected resetMapFilters(): void {
    if (this.type()) this.setType('');
    this.classes.set(new Set(this.classFilters.map((c) => c.value as string)));
    if (this.routeKey()) return;
    this.hiddenKinds.set(new Set());
    this.defects.set(false);
    this.hideUnassigned.set(false);
    this.links.set('hover');
  }

  protected setHops(h: string): void { this.hops.set(h); }

  protected classOn(c: string): boolean { return this.classes().has(c); }

  protected toggleClass(c: string): void {
    const next = new Set(this.classes());
    if (next.has(c)) next.delete(c); else next.add(c);
    this.classes.set(next);
  }

  protected kindIcon(k: GraphKind): string { return GRAPH_KIND_META[k]?.icon ?? 'circle'; }
  protected kindLabel(k: GraphKind): string { return GRAPH_KIND_META[k]?.labelKey ?? k; }

  protected exportGraph(): void {
    this.exporting.set(true);
    this.api.getBlob('/graph/export').subscribe({
      next: (blob) => {
        this.exporting.set(false);
        const url = URL.createObjectURL(blob);
        const a = document.createElement('a');
        a.href = url;
        a.download = 'graph.json';
        a.click();
        URL.revokeObjectURL(url);
      },
      error: () => {
        this.exporting.set(false);
        this.toast.danger(this.translate.instant('graph.toast.exportFailed'));
      },
    });
  }
}
