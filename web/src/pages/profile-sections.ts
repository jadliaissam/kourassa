/** The sections of the profile the phone's section nav scrolls to (MobileStudentProfile). */
export type ProfileSection = 'summary' | 'attendance' | 'grades' | 'progress' | 'identity' | 'note'
export const sectionId = (s: ProfileSection) => `student-details-sec-${s}`
