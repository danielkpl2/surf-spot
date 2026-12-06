import { httpResource } from '@angular/common/http';
import { Component, OnInit, computed, inject, input, output, signal } from '@angular/core';
import { FormBuilder, ReactiveFormsModule, Validators } from '@angular/forms';
import { Api, describeError } from '../api/api';
import { EmploymentStatus, Identity, IdentityKind } from '../api/models';

/** Create or edit an identity. Server-side validation errors are shown per field. */
@Component({
  selector: 'app-identity-form',
  imports: [ReactiveFormsModule],
  template: `
    <form [formGroup]="form" (ngSubmit)="submit()" class="card form">
      <h3>{{ identity() ? 'Edit identity' : 'New identity' }}</h3>
      <div class="grid">
        <label>Given name <input formControlName="givenName" /></label>
        <label>Family name <input formControlName="familyName" /></label>
        <label>Email <input formControlName="email" type="email" /></label>
        <label>Department <input formControlName="department" list="departments" /></label>
        <label>Job title <input formControlName="jobTitle" /></label>
        <label>
          Employment status
          <select formControlName="employmentStatus">
            @for (s of statuses; track s) {
              <option [value]="s">{{ s }}</option>
            }
          </select>
        </label>
        <label>
          Kind
          <select formControlName="kind">
            @for (k of kinds; track k) {
              <option [value]="k">{{ k }}</option>
            }
          </select>
        </label>
        @if (form.controls.kind.value !== 'human') {
          <label>
            Owner (accountable human)
            <select formControlName="ownerId">
              <option value="">choose…</option>
              @for (h of owners(); track h.id) {
                <option [value]="h.id">{{ h.givenName }} {{ h.familyName }}</option>
              }
            </select>
          </label>
        }
      </div>
      <datalist id="departments">
        <option value="Engineering"></option>
        <option value="Finance"></option>
      </datalist>
      @if (error()) {
        <p class="error">{{ error() }}</p>
        @for (f of fieldErrors(); track f[0]) {
          <p class="error small">{{ f[0] }}: {{ f[1] }}</p>
        }
      }
      <div class="actions">
        <button type="submit" class="primary" [disabled]="form.invalid || saving()">
          {{ saving() ? 'Saving…' : 'Save' }}
        </button>
        <button type="button" (click)="cancelled.emit()">Cancel</button>
      </div>
    </form>
  `,
})
export class IdentityForm implements OnInit {
  readonly identity = input<Identity>();
  readonly saved = output<Identity>();
  readonly cancelled = output<void>();

  private readonly api = inject(Api);
  protected readonly statuses: EmploymentStatus[] = ['active', 'inactive', 'terminated'];
  protected readonly kinds: IdentityKind[] = ['human', 'agent', 'service'];
  private readonly identities = httpResource<Identity[]>(() => '/api/identities');
  protected readonly owners = computed(() =>
    (this.identities.hasValue() ? this.identities.value() : []).filter(
      (i) => i.kind === 'human' && i.id !== this.identity()?.id,
    ),
  );
  protected readonly saving = signal(false);
  protected readonly error = signal('');
  protected readonly fieldErrors = signal<[string, string][]>([]);

  protected readonly form = inject(FormBuilder).nonNullable.group({
    givenName: ['', Validators.required],
    familyName: ['', Validators.required],
    email: ['', [Validators.required, Validators.email]],
    department: [''],
    jobTitle: [''],
    employmentStatus: ['active' as EmploymentStatus],
    kind: ['human' as IdentityKind],
    ownerId: [''],
  });

  ngOnInit(): void {
    const id = this.identity();
    if (id) {
      this.form.setValue({
        givenName: id.givenName,
        familyName: id.familyName,
        email: id.email,
        department: id.department,
        jobTitle: id.jobTitle,
        employmentStatus: id.employmentStatus,
        kind: id.kind,
        ownerId: id.ownerId ?? '',
      });
    }
  }

  protected async submit(): Promise<void> {
    this.saving.set(true);
    this.error.set('');
    this.fieldErrors.set([]);
    const current = this.identity();
    const raw = this.form.getRawValue();
    const value = { ...raw, ownerId: raw.kind === 'human' ? '' : raw.ownerId };
    try {
      const result = current
        ? await this.api.updateIdentity(current.id, {
            ...value,
            userName: current.userName,
            externalId: current.externalId,
          })
        : await this.api.createIdentity(value);
      this.saved.emit(result);
    } catch (err) {
      const { message, fields } = describeError(err);
      this.error.set(message);
      this.fieldErrors.set(Object.entries(fields));
    } finally {
      this.saving.set(false);
    }
  }
}
