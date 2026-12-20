package config

import "fmt"

// NavigationSettings reads the languages enabled for semantic navigation in this workspace.
func (s *ConfigService) NavigationSettings() (map[string]bool, error) {
	cfg, err := s.projectConfig()
	if err != nil {
		return nil, err
	}
	return cfg.NavigationLanguages, nil
}

// SetNavigationLanguage changes the persisted setting for one workspace language.
func (s *ConfigService) SetNavigationLanguage(language string, enabled bool) error {
	if s.project == nil {
		return fmt.Errorf("workspace configuration is unavailable")
	}
	cfg, err := s.projectConfig()
	if err != nil {
		return err
	}
	if cfg.NavigationLanguages == nil {
		cfg.NavigationLanguages = make(map[string]bool)
	}
	if enabled {
		cfg.NavigationLanguages[language] = true
	} else {
		delete(cfg.NavigationLanguages, language)
	}
	return s.project.Save(cfg)
}
