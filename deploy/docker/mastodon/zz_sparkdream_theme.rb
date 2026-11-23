# frozen_string_literal: true

# Spark Dream's look: dark by default, on a black background.
#
# Upstream has no server-wide default for the color scheme: a visitor who is
# not signed in, and a user who never chose, get "auto" (follow the system).
# Here both get "dark". A user's own choice under Preferences > Appearance
# (light, dark or auto) still wins.
#
# The black background is public/sparkdream/theme.css, linked right before the
# admin's Custom CSS so that box can still override it. It only restyles the
# dark scheme; the light scheme is upstream's.
#
# SPARKDREAM_DARK_THEME=false turns all of this off (upstream's look).
unless ENV['SPARKDREAM_DARK_THEME'] == 'false'
  module SparkdreamTheme
    CSS_PATH = '/sparkdream/theme.css'
    # in the URL, so a new image's stylesheet is never served from a cache
    CSS_DIGEST = Digest::SHA256.file(Rails.public_path.join('sparkdream', 'theme.css')).hexdigest.first(8)

    def color_scheme
      current_user&.setting_color_scheme || 'dark'
    end

    def custom_stylesheet
      safe_join([tag.link(rel: 'stylesheet', href: "#{CSS_PATH}?v=#{CSS_DIGEST}", media: 'all'), super].compact)
    end
  end

  Rails.application.config.to_prepare do
    # the stored default: what a user who never chose reads back, and what the
    # Appearance form shows them
    UserSettings.definition_for(:'web.color_scheme').instance_variable_set(:@default_value, 'dark')
    ThemeHelper.prepend(SparkdreamTheme)
  end
end
