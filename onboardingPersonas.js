// Starter identities from FedLite's onboarding presets at the Android release pin.
const onboardingPersonas = [
  ['Rita', 'she/her', '#BD93F9'],
  ['Maya', 'she/her', '#FF69B4'],
  ['Nora', 'she/her', '#50FA7B'],
  ['Leila', 'she/her', '#F1FA8C'],
  ['Sofia', 'she/her', '#FFB86C'],
  ['Leo', 'he/him', '#87CEFA'],
  ['Omar', 'he/him', '#FFD700'],
  ['Theo', 'he/him', '#00FFFF'],
  ['Ravi', 'he/him', '#FF5555'],
  ['Mateo', 'he/him', '#FF00FF'],
];

export function pickOnboardingPersona(random = Math.random) {
  const [name, pronouns, color] = onboardingPersonas[Math.floor(random() * onboardingPersonas.length)];
  return { name, pronouns, color, backstory: 'mobile_onboard_persona_' + name.toLowerCase() };
}
