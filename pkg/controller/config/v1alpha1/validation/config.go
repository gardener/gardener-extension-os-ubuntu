// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package validation

import (
	"net/url"
	"regexp"
	"slices"
	"strings"

	"k8s.io/apimachinery/pkg/util/sets"
	"k8s.io/apimachinery/pkg/util/validation/field"

	configv1alpha1 "github.com/gardener/gardener-extension-os-ubuntu/pkg/controller/config/v1alpha1"
	"github.com/gardener/gardener-extension-os-ubuntu/pkg/controller/config/v1alpha1/helper"
)

var (
	validPackageName       = regexp.MustCompile(`^[a-z0-9][a-z0-9.+-]+$`)
	validPackageVersion    = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9.+:~\-]*$`)
	validUbuntuVersion     = regexp.MustCompile(`^[0-9]+\.[0-9]+$`)
	validBuildSerial       = regexp.MustCompile(`^[0-9.]+$`)
	validAptRepositoryName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]*$`)
	validAptSuite          = regexp.MustCompile(`^[a-zA-Z0-9$][a-zA-Z0-9$._/-]*$`)
	validAptComponent      = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._/-]*$`)
	validNTPInterface      = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9.:_-]*$`)
	validNTPServer         = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9.:_-]*$`)
	validDaemonNames       = sets.New(configv1alpha1.SystemdTimesyncd, configv1alpha1.NTPD, configv1alpha1.NTPsec, configv1alpha1.None)
)

func ValidateExtensionConfig(config *configv1alpha1.ExtensionConfig) field.ErrorList {
	allErrs := field.ErrorList{}
	var rootPath *field.Path

	if config.NTP != nil {
		// Make sure daemon name is valid
		if !validDaemonNames.Has(config.NTP.Daemon) {
			allErrs = append(allErrs, field.NotSupported(rootPath.Child("daemon"), config.NTP.Daemon, validDaemonNames.UnsortedList()))
		}

		allErrs = append(allErrs, validateNTPUbuntuVersionOverrides(config.NTP.UbuntuVersionOverrides, rootPath.Child("ubuntuVersionOverrides"))...)

		// Check if user configured systemd-timesyncd daemon with ntpd config
		if config.NTP.NTPD != nil && !helper.IsDaemonConfigured(config.NTP, configv1alpha1.NTPD) {
			allErrs = append(allErrs, field.Forbidden(rootPath.Child("ntpd"), "NTPD config is only allowed if ntpd is selected as daemon or in an Ubuntu version override"))
		}

		if helper.IsDaemonConfigured(config.NTP, configv1alpha1.NTPD) && config.NTP.NTPD == nil {
			allErrs = append(allErrs, field.Required(rootPath.Child("ntpd"), "NTPD config is required if ntpd is selected as daemon or in an Ubuntu version override"))
		}

		if config.NTP.NTPD != nil {
			allErrs = append(allErrs, validateNTPDConfig(config.NTP.NTPD, rootPath.Child("ntpd"))...)
		}

		if helper.IsDaemonConfigured(config.NTP, configv1alpha1.NTPsec) && config.NTP.NTPsec == nil {
			allErrs = append(allErrs, field.Required(rootPath.Child("ntpsec"), "NTPsec config is required if ntpsec is selected as daemon or in an Ubuntu version override"))
		}

		if config.NTP.NTPsec != nil && !helper.IsDaemonConfigured(config.NTP, configv1alpha1.NTPsec) {
			allErrs = append(allErrs, field.Forbidden(rootPath.Child("ntpsec"), "NTPsec config is only allowed if ntpsec is selected as daemon or in an Ubuntu version override"))
		}

		if config.NTP.NTPsec != nil {
			allErrs = append(allErrs, validateNTPsecConfig(config.NTP.NTPsec, rootPath.Child("ntpsec"))...)
		}
	}

	if config.APTConfig != nil {
		allErrs = append(allErrs, validateAPTConfig(config.APTConfig, rootPath.Child("apt"))...)
	}

	allErrs = append(allErrs, validateAptRepositories(config.AptRepositories, rootPath.Child("aptRepositories"))...)
	allErrs = append(allErrs, validateDependencies(config.Dependencies, rootPath.Child("dependencies"))...)

	return allErrs
}

func validateNTPUbuntuVersionOverrides(overrides []configv1alpha1.NTPUbuntuVersionOverride, fldPath *field.Path) field.ErrorList {
	allErrs := field.ErrorList{}
	seenVersions := sets.New[string]()
	for i, override := range overrides {
		idxPath := fldPath.Index(i)
		switch {
		case override.UbuntuVersion == "":
			allErrs = append(allErrs, field.Required(idxPath.Child("ubuntuVersion"), "ubuntuVersion is required"))
		case !validUbuntuVersion.MatchString(override.UbuntuVersion):
			allErrs = append(allErrs, field.Invalid(idxPath.Child("ubuntuVersion"), override.UbuntuVersion, "must match format X.Y (e.g. 26.04)"))
		case seenVersions.Has(override.UbuntuVersion):
			allErrs = append(allErrs, field.Duplicate(idxPath.Child("ubuntuVersion"), override.UbuntuVersion))
		default:
			seenVersions.Insert(override.UbuntuVersion)
		}
		if !validDaemonNames.Has(override.Daemon) {
			allErrs = append(allErrs, field.NotSupported(idxPath.Child("daemon"), override.Daemon, validDaemonNames.UnsortedList()))
		}
	}
	return allErrs
}

func validateAptRepositories(config []configv1alpha1.AptRepository, fldPath *field.Path) field.ErrorList {
	allErrs := field.ErrorList{}
	seenNames := sets.New[string]()
	for i, repo := range config {
		repoPath := fldPath.Index(i)
		if repo.Name == "" {
			allErrs = append(allErrs, field.Required(repoPath.Child("name"), "name is required"))
		} else if !validAptRepositoryName.MatchString(repo.Name) {
			allErrs = append(allErrs, field.Invalid(repoPath.Child("name"), repo.Name, "must be a valid name (alphanumeric, dots, underscores, hyphens)"))
		} else if seenNames.Has(repo.Name) {
			allErrs = append(allErrs, field.Duplicate(repoPath.Child("name"), repo.Name))
		} else {
			seenNames.Insert(repo.Name)
		}
		if !isValidURL(repo.URI) {
			allErrs = append(allErrs, field.Invalid(repoPath.Child("uri"), repo.URI, "invalid URL"))
		}
		if repo.Key != "" && repo.KeyURL != "" {
			allErrs = append(allErrs, field.Forbidden(repoPath.Child("keyUrl"), "key and keyUrl are mutually exclusive"))
		}
        if repo.KeyURL != "" {
            if !isValidURL(repo.KeyURL) {
                allErrs = append(allErrs, field.Invalid(repoPath.Child("keyUrl"), repo.KeyURL, "invalid URL"))
            } else if !isHTTPSURL(repo.KeyURL) {
                allErrs = append(allErrs, field.Invalid(repoPath.Child("keyUrl"), repo.KeyURL, "must use the https scheme"))
            }
		}
		if repo.KeyFormat != "" {
			if repo.KeyURL == "" {
				allErrs = append(allErrs, field.Forbidden(repoPath.Child("keyFormat"), "keyFormat is only valid when keyUrl is set"))
			}
			if strings.ToLower(string(repo.KeyFormat)) != string(configv1alpha1.KeyFormatASC) && strings.ToLower(string(repo.KeyFormat)) != string(configv1alpha1.KeyFormatGPG) {
				allErrs = append(allErrs, field.NotSupported(repoPath.Child("keyFormat"), repo.KeyFormat, []string{string(configv1alpha1.KeyFormatASC), string(configv1alpha1.KeyFormatGPG)}))
			}
		}
		if repo.Suite != "" && !validAptSuite.MatchString(repo.Suite) {
			allErrs = append(allErrs, field.Invalid(repoPath.Child("suite"), repo.Suite, "must be a valid apt suite (alphanumeric, dots, underscores, slashes, hyphens)"))
		}
		for j, component := range repo.Components {
			if !validAptComponent.MatchString(component) {
				allErrs = append(allErrs, field.Invalid(repoPath.Child("components").Index(j), component, "must be a valid apt component (alphanumeric, dots, underscores, slashes, hyphens)"))
			}
		}
	}
	return allErrs
}

func validateDependencies(config []configv1alpha1.DependencyConfig, fldPath *field.Path) field.ErrorList {
	allErrs := field.ErrorList{}
	unconstrainedDeps := sets.New[string]()

	for i, dep := range config {
		depPath := fldPath.Index(i)
		if dep.Name == "" {
			allErrs = append(allErrs, field.Required(depPath.Child("name"), "name is required"))
		} else if !validPackageName.MatchString(dep.Name) {
			allErrs = append(allErrs, field.Invalid(depPath.Child("name"), dep.Name, "must be a valid apt package name (lowercase letters, digits, dots, hyphens, plus)"))
		}
		if dep.Version != "" && !validPackageVersion.MatchString(dep.Version) {
			allErrs = append(allErrs, field.Invalid(depPath.Child("version"), dep.Version, "must be a valid apt package version"))
		}
		if dep.UbuntuVersion != "" && !validUbuntuVersion.MatchString(dep.UbuntuVersion) {
			allErrs = append(allErrs, field.Invalid(depPath.Child("ubuntuVersion"), dep.UbuntuVersion, "must be a valid Ubuntu version (e.g. \"22.04\")"))
		}
		if dep.UbuntuBuildSerial != "" && !validBuildSerial.MatchString(dep.UbuntuBuildSerial) {
			allErrs = append(allErrs, field.Invalid(depPath.Child("ubuntuBuildSerial"), dep.UbuntuBuildSerial, "must be a numeric build serial (digits and dots)"))
		}

		if dep.Name != "" && dep.UbuntuVersion == "" && dep.UbuntuBuildSerial == "" {
			if unconstrainedDeps.Has(dep.Name) {
				allErrs = append(allErrs, field.Duplicate(depPath.Child("name"), dep.Name))
			} else {
				unconstrainedDeps.Insert(dep.Name)
			}
		}
	}
	return allErrs
}

func validateNTPDConfig(config *configv1alpha1.NTPDConfig, fldPath *field.Path) field.ErrorList {
	allErrs := field.ErrorList{}
	if len(config.Servers) == 0 {
		allErrs = append(allErrs, field.Required(fldPath.Child("servers"), "a list of NTP servers is required"))
	}
	allErrs = append(allErrs, validateNTPServers(config.Servers, fldPath.Child("servers"))...)
	allErrs = append(allErrs, validateNTPInterfaces(config.Interfaces, fldPath.Child("interfaces"))...)
	return allErrs
}

func validateNTPsecConfig(config *configv1alpha1.NTPsecConfig, fldPath *field.Path) field.ErrorList {
	allErrs := field.ErrorList{}
	if len(config.Servers) == 0 {
		allErrs = append(allErrs, field.Required(fldPath.Child("servers"), "a list of NTP servers is required"))
	}
	allErrs = append(allErrs, validateNTPServers(config.Servers, fldPath.Child("servers"))...)
	allErrs = append(allErrs, validateNTPInterfaces(config.Interfaces, fldPath.Child("interfaces"))...)
	return allErrs
}

func validateNTPServers(servers []string, fldPath *field.Path) field.ErrorList {
	allErrs := field.ErrorList{}
	for i, server := range servers {
		if !validNTPServer.MatchString(server) {
			allErrs = append(allErrs, field.Invalid(fldPath.Index(i), server, "must be a valid NTP server (hostname or IP address)"))
		}
	}
	return allErrs
}

func validateNTPInterfaces(interfaces []string, fldPath *field.Path) field.ErrorList {
	allErrs := field.ErrorList{}
	for i, iface := range interfaces {
		if !validNTPInterface.MatchString(iface) {
			allErrs = append(allErrs, field.Invalid(fldPath.Index(i), iface, "must be a valid interface name or address"))
		}
	}
	return allErrs
}

func validateAPTConfig(config *configv1alpha1.APTConfig, fldPath *field.Path) field.ErrorList {
	allErrs := field.ErrorList{}
	allErrs = append(allErrs, validateAPTArchive(config.Primary, fldPath.Child("primary"))...)
	allErrs = append(allErrs, validateAPTArchive(config.Security, fldPath.Child("security"))...)
	return allErrs
}

func validateAPTArchive(config []configv1alpha1.APTArchive, fldPath *field.Path) field.ErrorList {
	validArchitectureNames := sets.New(configv1alpha1.ArchDefault, configv1alpha1.AMD64, configv1alpha1.ARM64)
	allErrs := field.ErrorList{}
	for _, configArchive := range config {
		for _, arch := range configArchive.Arches {
			if !slices.Contains(validArchitectureNames.UnsortedList(), arch) {
				allErrs = append(allErrs, field.NotSupported(fldPath.Child("arches"), configArchive.Arches, validArchitectureNames.UnsortedList()))
			}
		}
		if !isValidURL(configArchive.URI) {
			allErrs = append(allErrs, field.Invalid(fldPath.Child("uri"), configArchive.URI, "invalid URL"))
		}
		for _, search := range configArchive.Search {
			if !isValidURL(search) {
				allErrs = append(allErrs, field.Invalid(fldPath.Child("search"), search, "invalid URL"))
			}
		}
	}
	return allErrs
}

func isValidURL(uri string) bool {
    if strings.ContainsFunc(uri, unicode.IsSpace) {
        return false
    }

	u, err := url.Parse(uri)
	if err != nil {
		return false
	}

	return u.Scheme != "" && u.Host != ""
}

func isHTTPSURL(uri string) bool {
	u, err := url.Parse(uri)
	if err != nil {
		return false
	}

	return strings.EqualFold(u.Scheme, "https")
}
