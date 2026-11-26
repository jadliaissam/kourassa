// The values of a project's fields, in the create dialog and the edit form.
import type { Project, ProjectKind, ProjectPatchInput } from '../projects-api'

export interface ProjectFormValues {
  title: string
  kind: ProjectKind
  description_md: string
  company_name: string
  external_supervisor: string
  semester_id: string
  starts_on: string
  ends_on: string
}

export function emptyForm(): ProjectFormValues {
  return {
    title: '',
    kind: 'pfe',
    description_md: '',
    company_name: '',
    external_supervisor: '',
    semester_id: '',
    starts_on: '',
    ends_on: '',
  }
}

export function formFromProject(p: Project): ProjectFormValues {
  return {
    title: p.title,
    kind: p.kind,
    description_md: p.description_md,
    company_name: p.company_name,
    external_supervisor: p.external_supervisor,
    semester_id: p.semester_id ?? '',
    starts_on: p.starts_on ?? '',
    ends_on: p.ends_on ?? '',
  }
}

export function patchFromForm(v: ProjectFormValues): ProjectPatchInput {
  return {
    title: v.title,
    kind: v.kind,
    description_md: v.description_md,
    company_name: v.company_name,
    external_supervisor: v.external_supervisor,
    semester_id: v.semester_id || null,
    starts_on: v.starts_on || null,
    ends_on: v.ends_on || null,
  }
}
