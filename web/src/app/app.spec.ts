import { HttpErrorResponse } from '@angular/common/http';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { clientPageUrl, describeError } from './api/api';
import { App } from './app';

describe('App', () => {
  it('renders the navigation', async () => {
    await TestBed.configureTestingModule({
      imports: [App],
      providers: [provideRouter([])],
    }).compileComponents();
    const fixture = TestBed.createComponent(App);
    await fixture.whenStable();
    const links = Array.from((fixture.nativeElement as HTMLElement).querySelectorAll('nav a')).map(
      (a) => a.textContent?.trim(),
    );
    expect(links).toEqual([
      'Overview',
      'Identities',
      'Roles & policies',
      'Applications',
      'Operations',
      'Audit',
    ]);
  });
});

describe('describeError', () => {
  it('uses the API error body and field errors', () => {
    const err = new HttpErrorResponse({
      status: 400,
      error: { error: 'validation failed', fields: { email: 'required' } },
    });
    expect(describeError(err)).toEqual({
      message: 'validation failed',
      fields: { email: 'required' },
    });
  });

  it('explains an unreachable API', () => {
    expect(describeError(new HttpErrorResponse({ status: 0 })).message).toContain('Cannot reach');
  });
});

describe('clientPageUrl', () => {
  it('derives the client page from the SCIM base URL', () => {
    expect(clientPageUrl('http://localhost:8081/scim/v2')).toBe('http://localhost:8081/');
  });
});
